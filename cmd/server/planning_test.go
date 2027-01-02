package main

import (
	"context"
	"encoding/json"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/server"
	"net/http/httptest"
	"strings"
	"testing"
)

type identity struct{}

func (identity) VerifyCaller(_ context.Context, a gitea.AuthHeaders) (gitea.CallerIdentity, error) {
	return gitea.CallerIdentity{Authenticated: a.Cookie != "", IsAdmin: a.Cookie == "role=admin"}, nil
}
func (identity) CanAccessRepo(context.Context, string, string, gitea.AuthHeaders) (bool, error) {
	return false, nil
}

func TestPlanningAccess(t *testing.T) {
	auth := server.NewAuthenticator(identity{}, false)
	auth.SetRunnerToken("test")
	h := server.NewHandler(config.Config{BasePath: "/_ext/dispatch"}, nil)
	registerPlanning(h, auth, nil, nil, nil, nil, nil)
	for _, tc := range []struct {
		cookie, token string
		status        int
	}{
		{"", "", 401}, {"role=member", "", 403}, {"role=admin", "", 200}, {"", "Bearer test", 200},
	} {
		r := httptest.NewRequest("POST", "/_ext/dispatch/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Cookie", tc.cookie)
		r.Header.Set("Authorization", tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || w.Code == 200 && !strings.Contains(w.Body.String(), "apply_plan") {
			t.Fatal(w)
		}
	}
	r := httptest.NewRequest("POST", "/_ext/dispatch/api/v1/repos/o/r/plan/apply", strings.NewReader(`{"dry_run":true,"tasks":[{"key":"A","title":"A","depends_on":["A"]}]}`))
	r.Header.Set("Authorization", "Bearer test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var result struct{ Error string }
	if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &result) != nil || !strings.Contains(result.Error, "A -> A") {
		t.Fatal(w)
	}
}
