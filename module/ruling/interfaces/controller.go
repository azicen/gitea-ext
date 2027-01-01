package interfaces

import (
	"encoding/json"
	"errors"
	repoweb "gitea-ext/module/repo/interfaces"
	"gitea-ext/module/ruling/domain"
	"gitea-ext/pkg/server"
	"io"
	"net/http"
	"strconv"
)

type Controller struct {
	repoweb.Resolver
	s *domain.Service
	a *server.Authenticator
}

func NewController(s *domain.Service, a *server.Authenticator) *Controller {
	return &Controller{s: s, a: a}
}

const path = "/api/v1/rulings"

func (c *Controller) Register(h *server.Handler) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+path, c.list)
	mux.HandleFunc("POST "+path, c.create)
	mux.HandleFunc("GET "+path+"/{id}", c.item)
	mux.HandleFunc("POST "+path+"/{id}/decide", c.item)
	mux.HandleFunc("POST "+path+"/{id}/amendments", c.item)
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
	case errors.Is(err, domain.ErrInvalid):
		fail(w, 400, err)
	case errors.Is(err, domain.ErrNotFound):
		fail(w, 404, err)
	case errors.Is(err, domain.ErrConflict):
		fail(w, 409, err)
	default:
		fail(w, 500, errors.New("internal error"))
	}
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, domain.ErrInvalid)
		return false
	}
	return true
}
func (c *Controller) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := domain.ListFilter{Owner: q.Get("owner"), Repo: q.Get("repo"), Status: q.Get("status"), Category: q.Get("category")}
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
	if err := server.CheckSameOrigin(r); err != nil {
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
	if status, err := c.a.RequireRepoWrite(r, in.Owner, in.Repo); err != nil {
		fail(w, status, err)
		return
	}
	item, err := c.s.Create(r.Context(), in)
	respond(w, 201, item, err)
}
func (c *Controller) item(w http.ResponseWriter, r *http.Request) {
	read := r.Method == "GET" || r.Method == "HEAD"
	if err := server.CheckSameOrigin(r); !read && err != nil {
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
	if status, err := c.a.RequireRepoWrite(r, item.Owner, item.Repo); err != nil {
		fail(w, status, err)
		return
	}
	if r.Pattern == "POST "+path+"/{id}/amendments" {
		var in domain.AmendmentInput
		if !decode(w, r, &in) {
			return
		}
		a, err := c.s.AddAmendment(ctx, id, in)
		respond(w, 201, a, err)
		return
	}
	var in domain.DecideInput
	if !decode(w, r, &in) {
		return
	}
	item, err = c.s.Decide(ctx, id, in)
	respond(w, 200, item, err)
}
