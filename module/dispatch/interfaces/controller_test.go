package interfaces_test

import (
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/module/dispatch/infras"
	"gitea-ext/module/dispatch/interfaces"
	"gitea-ext/pkg/config"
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
