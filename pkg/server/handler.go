package server

import (
	"encoding/json"
	"errors"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
)

type Handler struct {
	cfg           config.Config
	static        fs.FS
	exact, prefix map[string]http.HandlerFunc
}

func NewHandler(cfg config.Config, static fs.FS) *Handler {
	h := &Handler{cfg, static, map[string]http.HandlerFunc{}, map[string]http.HandlerFunc{}}
	h.Register("/healthz", h.handleHealth)
	return h
}

func (h *Handler) Register(p string, f http.HandlerFunc)       { h.exact[p] = f }
func (h *Handler) RegisterPrefix(p string, f http.HandlerFunc) { h.prefix[p] = f }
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

	r = r.Clone(r.Context())
	r.URL.Path = subPath
	r.URL.RawPath = ""
	if fn := h.exact[subPath]; fn != nil {
		fn(w, r)
		return
	}
	best := ""
	for p := range h.prefix {
		if strings.HasPrefix(subPath, p) && len(p) > len(best) {
			best = p
		}
	}
	if best != "" {
		h.prefix[best](w, r)
		return
	}
	if strings.HasPrefix(subPath, "/admin/assets/") {
		subPath = strings.TrimPrefix(subPath, "/admin")
	}
	h.handleStatic(w, r, subPath)
}

func CheckSameOrigin(r *http.Request) error {
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		origin, err := url.Parse(origins[0])
		if len(origins) != 1 || err != nil || origin.Host == "" || origin.User != nil ||
			(origin.Scheme != "https" && origin.Scheme != "http") ||
			(!strings.EqualFold(origin.Host, r.Host) && !strings.EqualFold(origin.Host, r.Header.Get("X-Forwarded-Host"))) {
			return errors.New("invalid origin")
		}
	}
	return nil
}

func MapGiteaStatus(err error) int {
	var api *gitea.APIError
	if errors.As(err, &api) && api.StatusCode >= 400 && api.StatusCode < 600 {
		return api.StatusCode
	}
	return 502
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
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

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ValidRepoSegment(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}
