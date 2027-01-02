package interfaces

import (
	"context"
	"encoding/json"
	"errors"
	"gitea-ext/module/dispatch/domain"
	repoweb "gitea-ext/module/repo/interfaces"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/server"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type Controller struct {
	repoweb.Resolver
	validateToken func(context.Context, string) (gitea.User, error)
	userLister    func(context.Context, string, string, gitea.AuthHeaders) ([]gitea.User, error)
	s             *domain.Service
	a             *server.Authenticator
}

func NewController(s *domain.Service, a *server.Authenticator) *Controller {
	return &Controller{s: s, a: a}
}

const path = "/api/v1/dispatches"

func (c *Controller) Register(h *server.Handler) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/gitea/users", c.users)
	h.Register("/api/v1/gitea/users", mux.ServeHTTP)
	mux.HandleFunc("GET "+path, c.list)
	mux.HandleFunc("POST "+path, c.create)
	mux.HandleFunc("GET "+path+"/{id}", c.item)
	mux.HandleFunc("PATCH "+path+"/{id}", c.item)
	mux.HandleFunc("POST "+path+"/{id}/cancel", c.cancel)
	mux.HandleFunc("POST "+path+"/{id}/ci", c.runner(report(c.s.ReportCI)))
	mux.HandleFunc("POST "+path+"/{id}/review", c.runner(report(c.s.ReportReview)))
	mux.HandleFunc("POST "+path+"/claim", c.runner(c.claim))
	mux.HandleFunc("POST "+path+"/{id}/heartbeat", c.runner(c.dispatchHeartbeat))
	mux.HandleFunc("POST /api/v1/runners/register", c.runner(c.registerRunner))
	mux.HandleFunc("POST /api/v1/runners/{id}/heartbeat", c.runner(c.runnerHeartbeat))
	mux.HandleFunc("GET /api/v1/runners", c.runners)
	mux.HandleFunc("GET /api/v1/agents", c.agents)
	mux.HandleFunc("PUT /api/v1/agents/{name}", c.saveAgent)
	mux.HandleFunc("GET /api/v1/harnesses", c.harnesses)
	mux.HandleFunc("DELETE /api/v1/agents/{name}", c.deleteAgent)
	const tokens = "/api/v1/account-tokens"
	mux.HandleFunc("GET "+tokens, c.accountTokens)
	mux.HandleFunc("PUT "+tokens+"/{username}", c.accountTokens)
	mux.HandleFunc("DELETE "+tokens+"/{username}", c.accountTokens)
	for _, base := range []string{tokens, "/api/v1/runners", "/api/v1/agents", "/api/v1/harnesses"} {
		h.Register(base, mux.ServeHTTP)
		h.RegisterPrefix(base+"/", mux.ServeHTTP)
	}
	h.Register(path, mux.ServeHTTP)
	h.RegisterPrefix(path+"/", mux.ServeHTTP)
}
func fail(w http.ResponseWriter, status int, err error) {
	server.WriteJSON(w, status, map[string]string{"error": err.Error()})
}
func respond(w http.ResponseWriter, status int, v any, err error) {
	switch {
	case err == nil:
		server.WriteJSON(w, status, v)
	case errors.Is(err, domain.ErrAgentBusy), errors.Is(err, domain.ErrSlotBusy):
		fail(w, 409, err)
	case errors.Is(err, domain.ErrInvalid):
		fail(w, 400, err)
	case errors.Is(err, domain.ErrNotFound):
		fail(w, 404, err)

	default:
		fail(w, 500, errors.New("internal error"))
	}
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, domain.ErrInvalid)
		return false
	}
	return true
}
func (c *Controller) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := domain.ListFilter{Owner: q.Get("owner"), Repo: q.Get("repo"), Status: q.Get("status"), Agent: q.Get("agent")}
	if q.Has("issue") {
		n, err := strconv.ParseInt(q.Get("issue"), 10, 64)
		if err != nil || n <= 0 {
			fail(w, 400, domain.ErrInvalid)
			return
		}
		f.IssueNumber = n
	}
	if !c.ResolveRequest(w, r, &f.RepoID, &f.Owner, &f.Repo) {
		return
	}
	if err := f.Validate(); err != nil {
		fail(w, 400, err)
		return
	}
	if status, err := c.a.RequireRepoRead(r, f.Owner, f.Repo); err != nil {
		fail(w, status, err)
		return
	}
	items, err := c.s.List(r.Context(), f)
	if f.RepoID > 0 {
		for i := range items {
			items[i].Owner, items[i].Repo = f.Owner, f.Repo
		}
	}
	respond(w, 200, map[string]any{"items": items}, err)
}
func (c *Controller) create(w http.ResponseWriter, r *http.Request) {
	if err := server.CheckSameOrigin(r); !c.a.IsRunner(r) && err != nil {
		fail(w, 403, err)
		return
	}
	var in domain.CreateInput
	if !decode(w, r, &in) {
		return
	}
	if !c.ResolveRequest(w, r, &in.RepoID, &in.Owner, &in.Repo) {
		return
	}
	if err := in.Validate(); err != nil {
		fail(w, 400, err)
		return
	}
	if status, err := c.requireWrite(r, in.Owner, in.Repo); err != nil {
		fail(w, status, err)
		return
	}
	item, err := c.s.Create(r.Context(), in)
	respond(w, 201, item, err)
}
func (c *Controller) item(w http.ResponseWriter, r *http.Request) {
	read := r.Method == "GET" || r.Method == "HEAD"
	if err := server.CheckSameOrigin(r); !read && !c.a.IsRunner(r) && err != nil {
		fail(w, 403, err)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, 400, domain.ErrInvalid)
		return
	}
	ctx := r.Context()
	item, err := c.s.Get(ctx, id)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if item.RepoID > 0 && !c.ResolveRequest(w, r, &item.RepoID, &item.Owner, &item.Repo) {
		return
	}
	if read {
		if status, err := c.a.RequireRepoRead(r, item.Owner, item.Repo); err != nil {
			fail(w, status, err)
			return
		}
		server.WriteJSON(w, 200, item)
		return
	}
	if status, err := c.requireWrite(r, item.Owner, item.Repo); err != nil {
		fail(w, status, err)
		return
	}
	var in domain.UpdateInput
	if !decode(w, r, &in) {
		return
	}
	item, err = c.s.Update(ctx, id, in)
	respond(w, 200, item, err)
}

func (c *Controller) requireWrite(r *http.Request, owner, repo string) (int, error) {
	if c.a.IsRunner(r) {
		return 0, nil
	}
	return c.a.RequireRepoWrite(r, owner, repo)
}
func (c *Controller) runner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status, err := c.a.RequireRunner(r); err != nil {
			fail(w, status, err)
			return
		}
		if !c.a.IsRunner(r) && r.Header.Get("Cookie") != "" {
			if err := server.CheckSameOrigin(r); err != nil {
				fail(w, 403, err)
				return
			}
		}
		next(w, r)
	}
}
func (c *Controller) registerRunner(w http.ResponseWriter, r *http.Request) {
	var in domain.AgentRunner
	if !decode(w, r, &in) {
		return
	}
	respond(w, 200, struct{}{}, c.s.RegisterRunner(r.Context(), in.ID, in.Harnesses))
}
func (c *Controller) runnerHeartbeat(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, struct{}{}, c.s.HeartbeatRunner(r.Context(), r.PathValue("id")))
}
func (c *Controller) runners(w http.ResponseWriter, r *http.Request) {
	if status, err := c.a.RequireLogin(r); err != nil {
		fail(w, status, err)
		return
	}
	items, err := c.s.ListRunners(r.Context())
	respond(w, 200, map[string]any{"items": items}, err)
}
func (c *Controller) agents(w http.ResponseWriter, r *http.Request) {
	if status, err := c.a.RequireLogin(r); err != nil {
		fail(w, status, err)
		return
	}
	items, err := c.s.ListAgents(r.Context())
	respond(w, 200, map[string]any{"items": items}, err)
}
func (c *Controller) saveAgent(w http.ResponseWriter, r *http.Request) {
	if err := server.CheckSameOrigin(r); err != nil {
		fail(w, 403, err)
		return
	}
	if status, err := c.a.RequireAdmin(r); err != nil {
		fail(w, status, err)
		return
	}
	name := r.PathValue("name")
	agents, err := c.s.ListAgents(r.Context())
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	agent := domain.Agent{Enabled: true}
	for _, v := range agents {
		if v.Name == name {
			agent = v
			break
		}
	}
	if !decode(w, r, &agent) {
		return
	}
	agent.Name = name
	if err := c.s.UpsertAgent(r.Context(), agent); err != nil {
		respond(w, 0, nil, err)
		return
	}
	agents, err = c.s.ListAgents(r.Context())
	for _, v := range agents {
		if v.Name == name {
			agent = v
			break
		}
	}
	respond(w, 200, agent, err)
}
func (c *Controller) claim(w http.ResponseWriter, r *http.Request) {
	var in domain.ClaimInput
	if !decode(w, r, &in) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	item, err := c.s.ClaimDispatch(r.Context(), in)
	if err == nil && item != nil && item.RepoID > 0 && !c.ResolveRequest(w, r, &item.RepoID, &item.Owner, &item.Repo) {
		return
	}
	if item == nil && err == nil {
		w.WriteHeader(204)
		return
	}
	respond(w, 200, item, err)
}
func (c *Controller) dispatchHeartbeat(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, 400, domain.ErrInvalid)
		return
	}
	var in struct {
		RunnerID     string `json:"runner_id"`
		Stage        string `json:"stage"`
		LeaseSeconds int    `json:"lease_seconds"`
	}
	if !decode(w, r, &in) {
		return
	}
	respond(w, 200, struct{}{}, c.s.HeartbeatDispatch(r.Context(), id, in.RunnerID, in.Stage, in.LeaseSeconds))
}

func (c *Controller) SetUserLister(list func(context.Context, string, string, gitea.AuthHeaders) ([]gitea.User, error)) {
	c.userLister = list
}

func (c *Controller) users(w http.ResponseWriter, r *http.Request) {
	if status, err := c.a.RequireLogin(r); err != nil {
		fail(w, status, err)
		return
	}
	items := []map[string]string{}
	if c.userLister != nil {
		q := r.URL.Query()
		users, err := c.userLister(r.Context(), q.Get("owner"), q.Get("repo"), gitea.AuthHeaders{Authorization: r.Header.Get("Authorization"), Cookie: r.Header.Get("Cookie")})
		if err != nil {
			fail(w, http.StatusBadGateway, errors.New("gitea user search failed"))
			return
		}
		for _, u := range users {
			items = append(items, map[string]string{"username": u.Username, "full_name": u.FullName, "type": u.Type})
		}
	}
	server.WriteJSON(w, 200, map[string]any{"items": items})
}

func report[T any](fn func(context.Context, int64, T) (*domain.DispatchRun, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			fail(w, 400, domain.ErrInvalid)
			return
		}
		var in T
		if !decode(w, r, &in) {
			return
		}
		v, err := fn(r.Context(), id, in)
		respond(w, 200, v, err)
	}
}
func (c *Controller) harnesses(w http.ResponseWriter, r *http.Request) {
	if status, err := c.a.RequireLogin(r); err != nil {
		fail(w, status, err)
		return
	}
	items, err := c.s.ListHarnesses(r.Context())
	respond(w, 200, map[string]any{"items": items}, err)
}
func (c *Controller) deleteAgent(w http.ResponseWriter, r *http.Request) {
	if err := server.CheckSameOrigin(r); err != nil {
		fail(w, 403, err)
		return
	}
	if status, err := c.a.RequireAdmin(r); err != nil {
		fail(w, status, err)
		return
	}
	name := r.PathValue("name")
	if err := c.s.DeleteAgent(r.Context(), name); err != nil {
		respond(w, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *Controller) cancel(w http.ResponseWriter, r *http.Request) {
	if err := server.CheckSameOrigin(r); err != nil {
		fail(w, 403, err)
		return
	}
	if status, err := c.a.RequireAdmin(r); err != nil {
		fail(w, status, err)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, 400, domain.ErrInvalid)
		return
	}
	run, err := c.s.CancelDispatch(r.Context(), id)
	respond(w, 200, run, err)
}

func (c *Controller) SetTokenValidator(validate func(context.Context, string) (gitea.User, error)) {
	c.validateToken = validate
}

var accountName = regexp.MustCompile(`^[A-Za-z0-9]+([._-][A-Za-z0-9]+)*$`)

func (c *Controller) accountTokens(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if err := server.CheckSameOrigin(r); err != nil {
			fail(w, 403, err)
			return
		}
	}
	if status, err := c.a.RequireAdmin(r); err != nil {
		fail(w, status, err)
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		items, err := c.s.ListAccountTokens(ctx)
		respond(w, 200, map[string]any{"items": items}, err)
		return
	}
	user := r.PathValue("username")
	if len(user) > 40 || !accountName.MatchString(user) {
		fail(w, 400, errors.New("账号名无效"))
		return
	}
	if r.Method == http.MethodDelete {
		if err := c.s.DeleteAccountToken(ctx, user); err != nil {
			respond(w, 0, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		fail(w, 400, errors.New("令牌不能为空"))
		return
	}
	if c.validateToken != nil {
		u, err := c.validateToken(ctx, token)
		if err != nil {
			fail(w, 400, errors.New("令牌无效或已过期"))
			return
		}
		if u.Username == "" {
			u.Username = u.Login
		}
		if !strings.EqualFold(u.Username, user) {
			fail(w, 400, errors.New("该令牌属于 @"+u.Username+"，与账号 @"+user+" 不匹配"))
			return
		}
	}
	item, err := c.s.UpsertAccountToken(ctx, user, token)
	respond(w, 200, map[string]any{"item": item}, err)
}
