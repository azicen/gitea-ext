package interfaces_test

import (
	"context"
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/module/dispatch/infras"
	"gitea-ext/module/dispatch/interfaces"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/gorm"
	"gitea-ext/pkg/server"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBusyResponse(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	if err := s.UpsertSlot(ctx, domain.AgentSlot{Name: "a", Roles: []string{"executor"}, MaxConcurrency: 1, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, domain.CreateInput{Owner: "a", Repo: "b", Title: "work", Status: "queued"}); err != nil {
		t.Fatal(err)
	}
	auth := server.NewAuthenticator(nil, false)
	auth.SetRunnerToken("secret")
	h := server.NewHandler(config.Config{}, nil)
	interfaces.NewController(s, auth).Register(h)
	req := httptest.NewRequest("POST", "/api/v1/dispatches/claim", strings.NewReader(`{"runner_id":"r","agents":["a"]}`))
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 409 {
		t.Fatal(w.Code, w.Body)
	}
}

type identity struct {
	server.AuthGateway
	admin bool
}

func (i identity) VerifyCaller(context.Context, gitea.AuthHeaders) (gitea.CallerIdentity, error) {
	return gitea.CallerIdentity{Authenticated: true, IsAdmin: i.admin}, nil
}
func TestSlotAccount(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	s := domain.NewService(infras.NewRepository(db))
	register := func() {
		if err := s.RegisterRunner(t.Context(), "r", []domain.RunnerCapability{{Agent: "a"}}); err != nil {
			t.Fatal(err)
		}
	}
	register()
	check := func(admin bool, method, path, body string, status int, want string) {
		t.Helper()
		h := server.NewHandler(config.Config{}, nil)
		interfaces.NewController(s, server.NewAuthenticator(identity{admin: admin}, false)).Register(h)
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status || !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Code, w.Body)
		}
	}
	check(false, "GET", "runners", "", 200, `"runner_id":"r"`)
	check(false, "GET", "slots", "", 200, `"gitea_username":"a"`)
	check(false, "PUT", "slots/a", "{}", 403, "")
	check(true, "PUT", "slots/a", `{"gitea_username":" bot "}`, 200, `"gitea_username":"bot"`)
	register()
	check(true, "PUT", "slots/a", `{"enabled":false}`, 200, `"gitea_username":"bot"`)
}
