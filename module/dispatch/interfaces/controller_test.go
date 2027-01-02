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
	if err := s.UpsertAgent(ctx, domain.Agent{Harness: "a", Tiers: []string{"medium"}, Name: "a", Roles: []string{"executor"}, MaxConcurrency: 1, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, domain.CreateInput{Owner: "a", Repo: "b", Title: "work", Status: "queued"}); err != nil {
		t.Fatal(err)
	}
	auth := server.NewAuthenticator(nil, false)
	auth.SetRunnerToken("secret")
	h := server.NewHandler(config.Config{}, nil)
	interfaces.NewController(s, auth).Register(h)
	req := httptest.NewRequest("POST", "/api/v1/dispatches/claim", strings.NewReader(`{"runner_id":"r","harnesses":["a"]}`))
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
func TestAgentAccount(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	s := domain.NewService(infras.NewRepository(db))
	register := func() {
		if err := s.RegisterRunner(t.Context(), "r", []domain.RunnerHarness{{Name: "cli"}}); err != nil {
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
	check(false, "GET", "agents", "", 200, `"items":[]`)
	check(false, "PUT", "agents/a", "{}", 403, "")
	check(true, "PUT", "agents/a", `{"harness":"cli","roles":["executor"],"tiers":["medium"],"max_concurrency":1,"gitea_username":" bot "}`, 200, `"gitea_username":"bot"`)
	register()
	check(true, "PUT", "agents/a", `{"enabled":false}`, 200, `"gitea_username":"bot"`)
	check(false, "GET", "harnesses", "", 200, `"name":"cli"`)
	check(false, "DELETE", "agents/a", "", 403, "")
	check(true, "DELETE", "agents/a", "", 204, "")
	check(false, "GET", "agents", "", 200, `"items":[]`)
}

func TestGiteaUsers(t *testing.T) {
	c := interfaces.NewController(nil, server.NewAuthenticator(nil, true))
	h := server.NewHandler(config.Config{}, nil)
	c.Register(h)
	check := func(want string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/v1/gitea/users", nil)
		req.Header.Set("Cookie", "test=1")
		h.ServeHTTP(w, req)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	check(`{"items":[]}`)
	c.SetUserLister(func(_ context.Context, _, _ string, a gitea.AuthHeaders) ([]gitea.User, error) {
		if a.Cookie != "test=1" {
			t.Error("missing cookie")
		}
		return []gitea.User{{Username: "a", FullName: "A", Type: "Bot"}}, nil
	})
	check(`{"items":[{"full_name":"A","type":"Bot","username":"a"}]}`)
}

func TestListHarnessOptions(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	s := domain.NewService(infras.NewRepository(db))
	ctx := t.Context()
	for _, id := range []string{"a", "b", "c"} {
		if err := s.RegisterRunner(ctx, id, []domain.RunnerHarness{{Name: "cli", AvailableModels: []string{"m", id}, AvailableEfforts: []string{"high", id}}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ limit, want string }{{"a", "b,c"}, {"c", ""}} {
		if err := db.Exec("UPDATE agent_runners SET last_heartbeat_at='2000-01-01' WHERE runner_id<=?", tc.limit).Error; err != nil {
			t.Fatal(err)
		}
		agents, err := s.ListHarnesses(ctx)
		if tc.want == "" && err == nil && len(agents) == 0 {
			continue
		}
		if err != nil || len(agents) != 1 || strings.Join(agents[0].AvailableModels, ",") != "m,"+tc.want || strings.Join(agents[0].AvailableEfforts, ",") != "high,"+tc.want {
			t.Fatal(agents, err)
		}
	}
}

func TestAccountTokens(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	repo := infras.NewRepository(db)
	c := interfaces.NewController(domain.NewService(repo), server.NewAuthenticator(identity{admin: true}, false))
	c.SetTokenValidator(func(_ context.Context, token string) (gitea.User, error) {
		switch token {
		case "sample":
			return gitea.User{Username: "Bot"}, nil
		case "wrong":
			return gitea.User{Username: "other"}, nil
		}
		return gitea.User{}, context.Canceled
	})
	h := server.NewHandler(config.Config{}, nil)
	c.Register(h)
	check := func(method, suffix, token string, status int, want string) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/account-tokens"+suffix, strings.NewReader(`{"token":"`+token+`"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), "sample") {
			t.Fatalf("unexpected %s response %d", method, w.Code)
		}
	}
	check("PUT", "/bot", "sample", 200, `"username":"bot"`)
	check("PUT", "/bot", "expired", 400, "令牌无效或已过期")
	check("PUT", "/bot", "wrong", 400, "该令牌属于 @other，与账号 @bot 不匹配")
	check("GET", "", "", 200, "updated_at")
	if value, e := repo.GetAccountToken(t.Context(), "BOT"); e != nil || value != "sample" {
		t.Fatal("unexpected token after rejection")
	}
	check("DELETE", "/bot", "", 204, "")
	if value, e := repo.GetAccountToken(t.Context(), "bot"); e != nil || value != "" {
		t.Fatal("delete failed")
	}
}
