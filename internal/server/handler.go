package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"gitea-ext/internal/config"
	"gitea-ext/internal/dag"
	"gitea-ext/internal/gitea"
)

// Handler serves the DAG API, Gitea webhook invalidation endpoint, and embedded web UI.
type Handler struct {
	cfg    config.Config
	dagSvc *dag.Service
	static fs.FS
}

// NewHandler constructs an HTTP handler rooted at both "/" and cfg.BasePath.
func NewHandler(cfg config.Config, dagSvc *dag.Service, staticFS fs.FS) http.Handler {
	h := &Handler{
		cfg:    cfg,
		dagSvc: dagSvc,
		static: staticFS,
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Path

	// Ensure BASE_PATH without trailing slash redirects so relative asset/API paths resolve properly.
	if h.cfg.BasePath != "" && reqPath == h.cfg.BasePath {
		target := h.cfg.BasePath + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	subPath := reqPath
	if h.cfg.BasePath != "" && strings.HasPrefix(reqPath, h.cfg.BasePath+"/") {
		subPath = strings.TrimPrefix(reqPath, h.cfg.BasePath)
	}

	switch subPath {
	case "/api/v1/repo-status":
		h.handleRepoStatus(w, r)
	case "/api/v1/dependencies":
		h.handleAddDependency(w, r)
	case "/healthz":
		h.handleHealth(w, r)
	case "/api/v1/dag":
		h.handleDAG(w, r)
	case "/api/v1/ready":
		h.handleReady(w, r)
	case "/api/v1/webhook":
		h.handleWebhook(w, r)
	default:
		h.handleStatic(w, r, subPath)
	}
}

func (h *Handler) handleAddDependency(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, msg string) { writeJSON(w, status, map[string]string{"error": msg}) }
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		fail(http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		origin, err := url.Parse(origins[0])
		if len(origins) != 1 || err != nil || origin.Host == "" || origin.User != nil ||
			(origin.Scheme != "https" && origin.Scheme != "http") ||
			(!strings.EqualFold(origin.Host, r.Host) && !strings.EqualFold(origin.Host, r.Header.Get("X-Forwarded-Host"))) {
			fail(http.StatusForbidden, "invalid origin")
			return
		}
	}
	var input struct {
		Owner     string `json:"owner"`
		Repo      string `json:"repo"`
		Issue     int64  `json:"issue"`
		DependsOn int64  `json:"depends_on"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || json.Unmarshal(body, &input) != nil {
		fail(http.StatusBadRequest, "invalid request body")
		return
	}
	owner, repo := strings.TrimSpace(input.Owner), strings.TrimSpace(input.Repo)

	if !validName(owner) || !validName(repo) || input.Issue <= 0 || input.DependsOn <= 0 || input.Issue == input.DependsOn {
		fail(http.StatusBadRequest, "invalid dependency")
		return
	}
	auth := gitea.AuthHeaders{Cookie: r.Header.Get("Cookie"), Authorization: r.Header.Get("Authorization")}
	if err := h.dagSvc.AddDependency(r.Context(), owner, repo, input.Issue, input.DependsOn, auth); err != nil {
		status := http.StatusBadGateway
		var apiErr *gitea.APIError
		if errors.As(err, &apiErr) {
			status = apiErr.StatusCode
		}
		fail(status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleDAG(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	owner, repo, projectID, refresh, err := h.parseRepoParams(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	auth := gitea.AuthHeaders{
		Cookie:        r.Header.Get("Cookie"),
		Authorization: r.Header.Get("Authorization"),
	}
	g, err := h.dagSvc.GetGraph(r.Context(), owner, repo, projectID, r.URL.Query().Get("scope"), refresh, auth)
	if err != nil {
		status := http.StatusBadGateway
		if gitea.IsStatus(err, http.StatusUnauthorized) {
			status = http.StatusUnauthorized
		} else if gitea.IsStatus(err, http.StatusForbidden) {
			status = http.StatusForbidden
		} else if gitea.IsStatus(err, http.StatusNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (h *Handler) handleReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	owner, repo, projectID, refresh, err := h.parseRepoParams(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	auth := gitea.AuthHeaders{
		Cookie:        r.Header.Get("Cookie"),
		Authorization: r.Header.Get("Authorization"),
	}
	resp, err := h.dagSvc.GetReady(r.Context(), owner, repo, projectID, r.URL.Query().Get("scope"), refresh, auth)
	if err != nil {
		status := http.StatusBadGateway
		if gitea.IsStatus(err, http.StatusUnauthorized) {
			status = http.StatusUnauthorized
		} else if gitea.IsStatus(err, http.StatusForbidden) {
			status = http.StatusForbidden
		} else if gitea.IsStatus(err, http.StatusNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read request body"})
		return
	}
	if h.cfg.WebhookSecret != "" {
		sig := strings.TrimSpace(r.Header.Get("X-Gitea-Signature"))
		if !verifyHMACSHA256(body, h.cfg.WebhookSecret, sig) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid webhook signature"})
			return
		}
	}

	var payload struct {
		Repository struct {
			FullName string `json:"full_name"`
			Name     string `json:"name"`
			Owner    struct {
				Login    string `json:"login"`
				Username string `json:"username"`
			} `json:"owner"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload"})
		return
	}

	owner := payload.Repository.Owner.Login
	if owner == "" {
		owner = payload.Repository.Owner.Username
	}
	repo := payload.Repository.Name
	if (owner == "" || repo == "") && strings.Contains(payload.Repository.FullName, "/") {
		parts := strings.SplitN(payload.Repository.FullName, "/", 2)
		owner, repo = parts[0], parts[1]
	}
	if owner == "" || repo == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing repository in webhook payload"})
		return
	}

	removed := h.dagSvc.InvalidateRepo(owner, repo)
	writeJSON(w, http.StatusOK, map[string]any{
		"invalidated": removed,
		"repository":  owner + "/" + repo,
	})
}

func (h *Handler) handleStatic(w http.ResponseWriter, r *http.Request, subPath string) {
	if h.static == nil {
		http.NotFound(w, r)
		return
	}
	cleaned := strings.TrimPrefix(path.Clean("/"+subPath), "/")
	if cleaned == "" {
		cleaned = "index.html"
	}

	// Serve exact non-index file if present; otherwise serve index.html directly
	// (avoiding http.FileServer's automatic 301 redirect from /index.html -> ./).
	if cleaned != "index.html" {
		if f, err := h.static.Open(cleaned); err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/" + cleaned
				http.FileServer(http.FS(h.static)).ServeHTTP(w, r2)
				return
			}
		}
	}

	indexBytes, err := fs.ReadFile(h.static, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}

func (h *Handler) parseRepoParams(r *http.Request) (owner, repo string, projectID int64, refresh bool, err error) {
	q := r.URL.Query()
	owner = strings.TrimSpace(q.Get("owner"))
	if owner == "" {
		owner = h.cfg.DefaultOwner
	}
	repo = strings.TrimSpace(q.Get("repo"))
	if repo == "" {
		repo = h.cfg.DefaultRepo
	}
	if owner == "" || repo == "" {
		return "", "", 0, false, errInvalid("owner and repo query parameters are required")
	}

	switch r.URL.Query().Get("scope") {
	case "", "repo", "project":
	default:
		return "", "", 0, false, errInvalid("scope must be repo or project")
	}
	projectID = h.cfg.DefaultProject
	if raw := strings.TrimSpace(q.Get("project")); raw != "" {
		id, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || id <= 0 {
			return "", "", 0, false, errInvalid("project must be a positive integer")
		}
		projectID = id
	}

	rVal := strings.ToLower(strings.TrimSpace(q.Get("refresh")))
	refresh = rVal == "1" || rVal == "true" || rVal == "yes"
	return owner, repo, projectID, refresh, nil
}

type paramError string

func (e paramError) Error() string { return string(e) }

func errInvalid(msg string) error { return paramError(msg) }

func verifyHMACSHA256(body []byte, secret, signature string) bool {
	if signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(expected)), []byte(strings.ToLower(signature)))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func validName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}
func (h *Handler) handleRepoStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	owner, repo, _, refresh, err := h.parseRepoParams(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if !validName(owner) || !validName(repo) {
		writeJSON(w, 400, map[string]string{"error": "invalid owner or repo"})
		return
	}
	auth := gitea.AuthHeaders{
		Cookie:        r.Header.Get("Cookie"),
		Authorization: r.Header.Get("Authorization"),
	}
	enabled, err := h.dagSvc.IsRepoEnabled(r.Context(), owner, repo, refresh, auth)
	if err != nil {
		status := http.StatusBadGateway
		if gitea.IsStatus(err, http.StatusUnauthorized) {
			status = http.StatusUnauthorized
		} else if gitea.IsStatus(err, http.StatusForbidden) {
			status = http.StatusForbidden
		} else if gitea.IsStatus(err, http.StatusNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	if enabled && h.cfg.GiteaToken != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if _, err := h.dagSvc.ReconcileRepoLabels(ctx, owner, repo, refresh, auth); err != nil {
			log.Printf("repo status label reconciliation: %v", err)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"enabled": enabled, "topic": h.cfg.ManagedTopic})
}
