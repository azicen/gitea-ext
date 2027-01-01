package interfaces

import (
	"gitea-ext/module/repo/domain"
	"gitea-ext/pkg/server"
	"net/http"
	"strconv"
)

// Resolver canonicalizes repository coordinates before permission checks.
type Resolver struct{ Repos *domain.Service }

func (v Resolver) ResolveRequest(w http.ResponseWriter, r *http.Request, id *int64, owner, name *string) bool {
	if v.Repos == nil {
		return true
	}
	if r.Method == http.MethodGet && r.URL.Query().Has("repo_id") && *id == 0 {
		n, err := strconv.ParseInt(r.URL.Query().Get("repo_id"), 10, 64)
		if err != nil || n <= 0 {
			server.WriteJSON(w, 400, map[string]string{"error": "invalid repo_id"})
			return false
		}
		*id = n
	}
	if *id < 0 || *id == 0 && (!server.ValidRepoSegment(*owner) || !server.ValidRepoSegment(*name)) {
		server.WriteJSON(w, 400, map[string]string{"error": "invalid repository"})
		return false
	}
	st, err := v.Repos.Resolve(r.Context(), *id, *owner, *name, auth(r))
	if err != nil {
		server.WriteJSON(w, 502, map[string]string{"error": "repository lookup failed"})
		return false
	}
	*id, *owner, *name = st.RepoID, st.Owner, st.Repo
	return true
}
