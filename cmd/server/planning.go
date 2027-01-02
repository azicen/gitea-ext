package main

import (
	"encoding/json"
	"errors"
	dag "gitea-ext/module/dag/domain"
	dispatch "gitea-ext/module/dispatch/domain"
	"gitea-ext/module/plan"
	repo "gitea-ext/module/repo/domain"
	ruling "gitea-ext/module/ruling/domain"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/mcp"
	"gitea-ext/pkg/server"
	"io"
	"net/http"
	"slices"
)

func planningTools() []mcp.Tool {
	type obj = mcp.Object
	str := obj{"type": "string"}
	array := func(items obj) obj { return obj{"type": "array", "items": items} }
	schema := func(props obj, required ...string) obj {
		s := obj{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	scope := schema(obj{"owner": str, "repo": str}, "owner", "repo")
	task := schema(obj{"key": str, "title": str, "body_md": str, "milestone": str, "labels": array(str), "depends_on": array(str), "tier": obj{"type": "string", "enum": []string{"simple", "medium", "hard"}}}, "key", "title")
	input := schema(obj{"owner": str, "repo": str, "milestones": array(schema(obj{"title": str, "description": str}, "title")), "tasks": array(task)}, "owner", "repo", "tasks")
	return []mcp.Tool{
		{Name: "get_project_graph", Description: "Read repository DAG, milestones and status counts", InputSchema: scope},
		{Name: "list_rulings", Description: "List repository rulings by optional status", InputSchema: schema(obj{"owner": str, "repo": str, "status": str}, "owner", "repo")},
		{Name: "list_agents", Description: "List agents and online harnesses", InputSchema: schema(obj{})},
		{Name: "preview_plan", Description: "Validate and preview changes without writing. Dependencies are task keys or #issue numbers.", InputSchema: input},
		{Name: "apply_plan", Description: "Apply milestones, issues, labels and dependencies and reconcile status", InputSchema: input},
	}
}
func registerPlanning(h *server.Handler, auth *server.Authenticator, c *gitea.Client, repos *repo.Service, graphs *dag.Service, rulings *ruling.Service, agents *dispatch.Service) {
	svc := &plan.Service{Client: c, Reconcile: repos.ReconcileRepo}
	headers := func(r *http.Request) gitea.AuthHeaders {
		if auth.IsRunner(r) {
			return gitea.AuthHeaders{}
		}
		return gitea.AuthHeaders{Cookie: r.Header.Get("Cookie"), Authorization: r.Header.Get("Authorization")}
	}
	protect := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := server.CheckSameOrigin(r); err != nil {
				http.Error(w, err.Error(), 403)
				return
			}
			if status, err := auth.RequireRunner(r); err != nil {
				http.Error(w, err.Error(), status)
				return
			}
			next(w, r)
		}
	}
	apply := func(r *http.Request, o, n string, p plan.Request) (any, error) {
		if !p.Dry {
			defer graphs.InvalidateRepo(o, n)
		}
		return svc.Apply(r.Context(), o, n, p, headers(r))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/repos/{owner}/{repo}/plan/apply", protect(func(w http.ResponseWriter, r *http.Request) {
		o, n := r.PathValue("owner"), r.PathValue("repo")
		var p *plan.Request
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if !server.ValidRepoSegment(o) || !server.ValidRepoSegment(n) || err != nil || json.Unmarshal(b, &p) != nil || p == nil {
			server.WriteJSON(w, 400, mcp.Object{"error": "invalid plan request"})
			return
		}
		result, err := apply(r, o, n, *p)
		if err != nil {
			status := server.MapGiteaStatus(err)
			var invalid plan.Invalid
			if errors.As(err, &invalid) {
				status = 400
			}
			server.WriteJSON(w, status, mcp.Object{"error": err.Error()})
			return
		}
		server.WriteJSON(w, 200, result)
	}))
	h.RegisterPrefix("/api/v1/repos/", mux.ServeHTTP)
	rpc := mcp.Handler{Tools: planningTools(), Call: func(r *http.Request, name string, data json.RawMessage) (any, error) {
		var args struct {
			Owner, Repo, Status string
			plan.Request
		}
		if err := json.Unmarshal(data, &args); err != nil {
			return nil, err
		}
		ctx := r.Context()
		if name == "list_agents" {
			list, err := agents.ListAgents(ctx)
			if err != nil {
				return nil, err
			}
			pool, err := agents.ListHarnesses(ctx)
			return mcp.Object{"agents": list, "harnesses": slices.DeleteFunc(pool, func(h dispatch.HarnessInfo) bool { return h.OnlineRunners < 1 })}, err
		}
		o, n := args.Owner, args.Repo
		if !server.ValidRepoSegment(o) || !server.ValidRepoSegment(n) {
			return nil, errors.New("invalid owner or repo")
		}
		switch name {
		case "get_project_graph":
			return graphs.GetGraph(ctx, o, n, 0, "repo", true, headers(r))
		case "list_rulings":
			st, err := repos.Resolve(ctx, 0, o, n, headers(r))
			if err != nil {
				return nil, err
			}
			return rulings.List(ctx, ruling.ListFilter{RepoID: st.RepoID, Owner: o, Repo: n, Status: args.Status})
		default:
			args.Dry = name == "preview_plan"
			return apply(r, o, n, args.Request)
		}
	}}
	h.Register("/mcp", protect(rpc.ServeHTTP))
}
