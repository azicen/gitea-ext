package interfaces

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	dag "gitea-ext/module/dag/domain"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/server"
)

type Controller struct {
	a      *server.Authenticator
	cfg    config.Config
	dagSvc *dag.Service
	guard  dag.RepoGuard
}

func NewController(cfg config.Config, s *dag.Service, g dag.RepoGuard, a *server.Authenticator) *Controller {
	return &Controller{a, cfg, s, g}
}

func (h *Controller) Register(router *server.Handler) {
	router.Register("/api/v1/dag", h.handleDAG)
	router.Register("/api/v1/ready", h.handleReady)
	router.Register("/api/v1/dependencies", h.handleAddDependency)
	router.Register("/api/v1/webhook", h.handleWebhook)
}

func (h *Controller) handleAddDependency(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, msg string) { server.WriteJSON(w, status, map[string]string{"error": msg}) }
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		fail(http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if e := server.CheckSameOrigin(r); e != nil {
		fail(403, e.Error())
		return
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

	if !server.ValidRepoSegment(owner) || !server.ValidRepoSegment(repo) || input.Issue <= 0 || input.DependsOn <= 0 || input.Issue == input.DependsOn {
		fail(http.StatusBadRequest, "invalid dependency")
		return
	}
	if code, e := h.a.RequireRepoWrite(r, owner, repo); e != nil {
		fail(code, e.Error())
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
	server.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Controller) handleDAG(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		server.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	owner, repo, projectID, refresh, err := h.parseRepoParams(r)
	if err != nil {
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if code, e := h.a.RequireRepoRead(r, owner, repo); e != nil {
		server.WriteJSON(w, code, map[string]string{"error": e.Error()})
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
		server.WriteJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	server.WriteJSON(w, http.StatusOK, g)
}

func (h *Controller) handleReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		server.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	owner, repo, projectID, refresh, err := h.parseRepoParams(r)
	if err != nil {
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if code, e := h.a.RequireRepoRead(r, owner, repo); e != nil {
		server.WriteJSON(w, code, map[string]string{"error": e.Error()})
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
		server.WriteJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	server.WriteJSON(w, http.StatusOK, resp)
}

func (h *Controller) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		server.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read request body"})
		return
	}
	if h.cfg.WebhookSecret != "" {
		sig := strings.TrimSpace(r.Header.Get("X-Gitea-Signature"))
		if !verifyHMACSHA256(body, h.cfg.WebhookSecret, sig) {
			server.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid webhook signature"})
			return
		}
	}

	var payload struct {
		Action string `json:"action"`
		Issue  *struct {
			Number int64  `json:"number"`
			State  string `json:"state"`
			Labels []struct {
				Name string `json:"name"`
			} `json:"labels"`
		} `json:"issue"`
		Repository struct {
			ID       int64  `json:"id"`
			FullName string `json:"full_name"`
			Name     string `json:"name"`
			Owner    struct {
				Login    string `json:"login"`
				Username string `json:"username"`
			} `json:"owner"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload"})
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
	if !server.ValidRepoSegment(owner) || !server.ValidRepoSegment(repo) {
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "missing repository in webhook payload"})
		return
	}

	if h.guard != nil {
		if payload.Repository.ID > 0 {
			if err := h.guard.RefreshRepository(r.Context(), payload.Repository.ID, owner, repo); err != nil {
				server.WriteJSON(w, 500, map[string]string{"error": "repository refresh failed"})
				return
			}
		}
		issue := payload.Issue
		if (payload.Action == "label_updated" || payload.Action == "labeled") && issue != nil && issue.Number > 0 {
			names := make([]string, len(issue.Labels))
			for i, label := range issue.Labels {
				names[i] = label.Name
			}
			h.guard.SyncIssueStateFromLabelsAsync(payload.Repository.ID, owner, repo, issue.Number, issue.State, names)
		} else {
			h.guard.TriggerReconcileAsync(owner, repo, true, payload.Repository.ID)
		}
	}
	removed := h.dagSvc.InvalidateRepo(owner, repo)
	server.WriteJSON(w, http.StatusOK, map[string]any{
		"invalidated": removed,
		"repository":  owner + "/" + repo,
	})
}

func (h *Controller) parseRepoParams(r *http.Request) (owner, repo string, projectID int64, refresh bool, err error) {
	q := r.URL.Query()
	owner = strings.TrimSpace(q.Get("owner"))
	if owner == "" {
		owner = h.cfg.DefaultOwner
	}
	repo = strings.TrimSpace(q.Get("repo"))
	if repo == "" {
		repo = h.cfg.DefaultRepo
	}
	if !server.ValidRepoSegment(owner) || !server.ValidRepoSegment(repo) {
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
