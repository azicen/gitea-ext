package interfaces

import (
	"context"
	"encoding/json"
	"gitea-ext/module/repo/domain"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/server"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type Controller struct {
	a     *server.Authenticator
	s     *domain.Service
	cfg   config.Config
	token bool
}

func NewController(s *domain.Service, cfg config.Config, token bool, a *server.Authenticator) *Controller {
	return &Controller{a, s, cfg, token}
}

const admin = "/api/v1/admin/repos"

func (c *Controller) Register(h *server.Handler) {
	h.Register("/api/v1/repo-status", c.status)
	h.Register(admin, c.list)
	h.RegisterPrefix(admin+"/", c.write)
}

func auth(r *http.Request) gitea.AuthHeaders {
	return gitea.AuthHeaders{Cookie: r.Header.Get("Cookie"), Authorization: r.Header.Get("Authorization")}
}

func fail(w http.ResponseWriter, code int, msg string) {
	server.WriteJSON(w, code, map[string]string{"error": msg})
}

func (c *Controller) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		fail(w, 405, "method not allowed")
		return
	}
	q := r.URL.Query()
	o, n := strings.TrimSpace(q.Get("owner")), strings.TrimSpace(q.Get("repo"))
	if o == "" {
		o = c.cfg.DefaultOwner
	}
	if n == "" {
		n = c.cfg.DefaultRepo
	}
	if !server.ValidRepoSegment(o) || !server.ValidRepoSegment(n) {
		fail(w, 400, "invalid repository")
		return
	}
	if code, err := c.a.RequireRepoRead(r, o, n); err != nil {
		fail(w, code, err.Error())
		return
	}
	v := strings.ToLower(strings.TrimSpace(q.Get("refresh")))
	refresh := v == "1" || v == "true" || v == "yes"
	st, e := c.s.GetRepoStatus(r.Context(), o, n, refresh, auth(r))
	if e != nil {
		fail(w, server.MapGiteaStatus(e), "repository status failed")
		return
	}
	if st.Enabled && st.Config.EnableLabelGuard && c.token {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if _, e = c.s.ReconcileStatus(ctx, st, refresh, auth(r)); e != nil {
			log.Printf("status reconciliation: %v", e)
		}
	}
	server.WriteJSON(w, 200, map[string]any{"enabled": st.Enabled, "topic": st.Topic, "config": st.Config, "source": st.Source})
}

func (c *Controller) list(w http.ResponseWriter, r *http.Request) {
	if code, err := c.a.RequireAdmin(r); err != nil {
		fail(w, code, err.Error())
		return
	}

	if r.Method != "GET" {
		fail(w, 405, "method not allowed")
		return
	}
	items, e := c.s.ListManagedRepos(r.Context(), auth(r))
	if e != nil {
		fail(w, server.MapGiteaStatus(e), "仓库查询失败")
		return
	}
	server.WriteJSON(w, 200, map[string]any{"topic": c.s.ManagedTopic(), "items": items})
}

func (c *Controller) write(w http.ResponseWriter, r *http.Request) {
	if code, err := c.a.RequireAdmin(r); err != nil {
		fail(w, code, err.Error())
		return
	}

	if e := server.CheckSameOrigin(r); e != nil {
		fail(w, 403, e.Error())
		return
	}
	p := strings.Split(strings.TrimPrefix(r.URL.Path, admin+"/"), "/")
	if len(p) != 2 && (len(p) != 3 || p[2] != "reconcile") {
		fail(w, 404, "invalid path")
		return
	}
	o, n := strings.TrimSpace(p[0]), strings.TrimSpace(p[1])
	if !server.ValidRepoSegment(o) || !server.ValidRepoSegment(n) {
		fail(w, 400, "invalid repository")
		return
	}
	if len(p) == 3 && r.Method == "POST" {
		res, e := c.s.ReconcileRepoLabels(r.Context(), o, n, true, auth(r))
		if e != nil {
			fail(w, server.MapGiteaStatus(e), "标签修复失败")
			return
		}
		server.WriteJSON(w, 200, res)
		return
	}
	if len(p) != 2 || r.Method != "PUT" {
		fail(w, 405, "method not allowed")
		return
	}
	var input *settings
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	if dec.Decode(&input) != nil || input == nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid JSON")
		return
	}
	item, res, e := c.s.SaveConfig(r.Context(), input.config(o, n), auth(r))
	if item.FullName == "" {
		fail(w, 500, "配置保存失败")
		return
	}
	out := map[string]any{"item": item, "reconcile": res}
	if e != nil {
		log.Printf("save reconciliation: %v", e)
		out["reconcile_error"] = "标签修复失败"
	}
	server.WriteJSON(w, 200, out)
}
