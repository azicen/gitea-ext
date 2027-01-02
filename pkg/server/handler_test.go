package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	dagmodule "gitea-ext/module/dag"
	dag "gitea-ext/module/dag/domain"
	"gitea-ext/module/dispatch"
	"gitea-ext/module/repo"
	"gitea-ext/module/ruling"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/gorm"
	"gitea-ext/pkg/server"
)

type archiveGateway struct{}

func (archiveGateway) VerifyCaller(_ context.Context, a gitea.AuthHeaders) (gitea.CallerIdentity, error) {
	return gitea.CallerIdentity{Authenticated: a.Authorization != ""}, nil
}
func (archiveGateway) CanAccessRepo(_ context.Context, o, n string, a gitea.AuthHeaders) (bool, error) {
	return o == "alice" && n == "demo" && a.Authorization == "Bearer member", nil
}
func TestArchives(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	a := server.NewAuthenticator(archiveGateway{}, false)
	h := server.NewHandler(config.Config{}, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":42,"full_name":"alice/demo"}`))
	}))
	defer srv.Close()
	m, err := repo.NewModule(db, gitea.NewClient(srv.URL, srv.URL, "token"), config.Config{}, a)
	if err != nil {
		t.Fatal(err)
	}
	ruling.NewModule(db, a, m.Service).Controller.Register(h)
	dispatch.NewModule(db, a, m.Service).Controller.Register(h)
	const member = "Bearer member"
	call := func(method, path, token, body string, status int, want string) {
		t.Helper()
		r := httptest.NewRequest(method, "https://git.example.com/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
	}
	for _, path := range []string{"rulings", "dispatches"} {
		list := path + "?owner=alice&repo=demo&issue=2"
		body := `{"owner":"alice","repo":"demo","title":"test","issue_numbers":[2],"category":"needs_user","body_md":"original"}`
		for token, status := range map[string]int{"": 401, "Bearer denied": 403} {
			call("GET", list, token, "", status, "")
			call("POST", path, token, body, status, "")
		}
		call("POST", path, member, body, 201, `"id":1`)
		call("GET", list, member, "", 200, `"items":[{`)
		call("GET", path+"/1", "Bearer denied", "", 403, "")
		call("GET", path+"/9", member, "", 404, "")
	}
	call("POST", "rulings/1/decide", member, `{"decision_md":"yes"}`, 200, `"status":"resolved"`)
	call("POST", "rulings/1/decide", member, `{"decision_md":"no"}`, 409, "")
	call("POST", "rulings/1/amendments", member, `{"body_md":"note"}`, 201, `"body_md":"note"`)
	call("GET", "rulings/1", member, "", 200, `"amendment_count":1`)
	call("PATCH", "dispatches/1", member, `{"status":"failed","output_md":"result"}`, 200, `"status":"failed"`)
	call("GET", "dispatches/1", member, "", 200, `"output_md":"result"`)
}

func TestHandlers(t *testing.T) {
	var writes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/repos/alice/demo/projects":
			w.Write([]byte(`[{"id":1}]`))
		case "/api/v1/repos/alice/demo/projects/1/columns":
			w.Write([]byte(`[{"id":1}]`))
		case "/api/v1/repos/alice/demo/projects/1/columns/1/issues":
			w.Write([]byte(`[{"number":1}]`))
		case "/api/v1/repos/alice/demo/issues":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{
				{Number: 1, Title: "T1", State: "closed"},
				{Number: 2, Title: "T2", State: "open"},
			})
		case "/api/v1/repos/alice/demo/issues/1/dependencies":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{})
		case "/api/v1/repos/alice/demo/issues/2/dependencies":
			if r.Method == http.MethodPost {
				writes.Add(1)
				var payload map[string]any
				if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload) != 3 || payload["owner"] != "alice" || payload["repo"] != "demo" || payload["index"] != float64(1) {
					t.Errorf("unexpected payload %v", payload)
				}
				if r.Header.Get("Authorization") != "Bearer demo" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
					t.Error("unexpected dependency headers")
				}
				w.WriteHeader(http.StatusCreated)
				return
			}
			_ = json.NewEncoder(w).Encode([]gitea.Issue{{Number: 1}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	cfg := config.Config{DisableAuth: true,
		BasePath:       "/_ext/dispatch",
		GiteaBaseURL:   upstream.URL,
		GiteaPublicURL: "https://git.example.com",
		GiteaToken:     "tok",
		CacheTTL:       time.Minute,
	}
	client := gitea.NewClient(cfg.GiteaBaseURL, cfg.GiteaPublicURL, cfg.GiteaToken)
	mod := dagmodule.NewModule(client, nil, cfg, server.NewAuthenticator(client, cfg.DisableAuth))
	svc := mod.Service
	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>ok</html>")},
	}
	h := server.NewHandler(cfg, staticFS)
	mod.Controller.Register(h)

	for _, endpoint := range []string{"dag", "ready"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/_ext/dispatch/api/v1/"+endpoint+"?owner=alice&repo=demo&scope=bad", nil))
		if rec.Code != 400 {
			t.Fatal(endpoint, rec.Code)
		}
	}
	scoped := httptest.NewRecorder()
	h.ServeHTTP(scoped, httptest.NewRequest("GET", "/_ext/dispatch/api/v1/ready?owner=alice&repo=demo&project=1&scope=project", nil))
	var result dag.ReadyResponse
	if json.Unmarshal(scoped.Body.Bytes(), &result) != nil || result.Scope != "project" || result.Count != 0 || len(result.Items) != 0 {
		t.Fatal(scoped.Body.String())
	}
	t.Run("add dependency", func(t *testing.T) {
		const valid = `{"owner":"alice","repo":"demo","issue":2,"depends_on":1}`
		const origin = "https://git.example.com"
		for _, tc := range []struct {
			method, body, source string
			status               int
		}{
			{"GET", valid, "", 405},
			{"POST", valid, "https://git.example.com:8443", 403},
			{"POST", valid + "{}", "", 400},
			{"POST", valid + strings.Repeat(" ", 64<<10), "", 400},
			{"POST", strings.Replace(valid, "alice", "", 1), "", 400},
			{"POST", strings.Replace(valid, "demo", " ", 1), "", 400},
			{"POST", strings.Replace(valid, "2", "0", 1), "", 400},
			{"POST", strings.Replace(valid, "1", "0", 1), "", 400},
			{"POST", strings.Replace(valid, "2", "1", 1), "", 400},
			{"POST", valid, origin, 200},
		} {
			req := httptest.NewRequest(tc.method, origin+"/_ext/dispatch/api/v1/dependencies", strings.NewReader(tc.body))
			if tc.source != "" {
				req.Header.Set("Origin", tc.source)
			}
			req.Header.Set("Authorization", "Bearer demo")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status || (tc.status == 200 && strings.TrimSpace(rec.Body.String()) != `{"ok":true}`) {
				t.Fatalf("expected %d, got %d %s", tc.status, rec.Code, rec.Body.String())
			}
		}
		if writes.Load() != 1 || svc.InvalidateRepo("alice", "demo") != 0 {
			t.Fatal("expected one write and cleared cache")
		}
	})
	// 1. Health endpoint at root and under base path.
	for _, p := range []string{"/healthz", "/_ext/dispatch/healthz"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
	}

	// 2. Base path without trailing slash redirects preserving query string.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dispatch?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/_ext/dispatch/?owner=alice&repo=demo" {
		t.Fatalf("redirect got %d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	// 3. Missing params returns 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dispatch/api/v1/dag", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing params got %d, want 400", rec.Code)
	}

	// 4. DAG endpoint returns nodes & edges.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dispatch/api/v1/dag?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("dag endpoint got %d: %s", rec.Code, rec.Body.String())
	}
	var g dag.Graph
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatalf("decode dag: %v", err)
	}
	if g.Summary.Total != 2 || g.Summary.Ready != 1 {
		t.Fatalf("unexpected graph summary: %+v", g.Summary)
	}

	// 5. Ready endpoint.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dispatch/api/v1/ready?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ready endpoint got %d", rec.Code)
	}

	// 6. Webhook invalidation.
	body := []byte(`{"repository":{"full_name":"alice/demo","name":"demo","owner":{"login":"alice"}}}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_ext/dispatch/api/v1/webhook", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Static index served under "/_ext/dispatch/" without redirect loops.
	for _, p := range []string{"/_ext/dispatch/", "/_ext/dispatch/admin", "/_ext/dispatch/admin/"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "<html>ok</html>" {
			t.Fatalf("GET %s = %d body=%q, want 200", p, rec.Code, rec.Body.String())
		}
	}
}

func TestRepoStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":42,"full_name":"alice/demo"}`))
	}))
	defer srv.Close()
	h := repoHandler(t, srv.URL)
	for _, tc := range []struct {
		query   string
		status  int
		enabled bool
	}{
		{"", 400, false}, {"owner=..&repo=demo", 400, false}, {"owner=alice&repo=a%2Fb", 400, false},
		{"owner=alice&repo=demo", 200, false},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/_ext/dispatch/api/v1/repo-status?"+tc.query, nil))
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.query, w.Code)
		}
		if w.Code == 200 {
			var result struct {
				Enabled *bool
				Config  *struct{ Owner, Repo string }
			}
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Enabled == nil || *result.Enabled != tc.enabled || result.Config == nil || result.Config.Owner != "alice" || result.Config.Repo != "demo" {
				t.Fatal(w.Body.String())
			}
		}
	}
}

func repoHandler(t *testing.T, url string) *server.Handler {
	return testHandler(t, url, true)
}
func testHandler(t *testing.T, url string, disabled bool) *server.Handler {
	db, e := gorm.Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { gorm.Close(db) })
	cfg := config.Config{DisableAuth: disabled, BasePath: "/_ext/dispatch", CacheTTL: time.Minute}
	client := gitea.NewClient(url, url, "token")
	a := server.NewAuthenticator(client, cfg.DisableAuth)
	m, e := repo.NewModule(db, client, cfg, a)
	if e != nil {
		t.Fatal(e)
	}
	h := server.NewHandler(cfg, nil)
	m.Controller.Register(h)
	ruling.NewModule(db, a, m.Service).Controller.Register(h)
	dispatch.NewModule(db, a, m.Service).Controller.Register(h)
	dagmodule.NewModule(client, m.Service, cfg, a).Controller.Register(h)
	return h
}

func TestAdmin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/repos/alice/demo" {
			w.Write([]byte(`{"id":42,"full_name":"alice/demo"}`))
			return
		}
		if r.URL.Path == "/api/v1/repos/search" {
			w.Write([]byte(`{"ok":true,"data":[]}`))
			return
		}
		w.WriteHeader(403)
	}))
	defer srv.Close()
	h := repoHandler(t, srv.URL)
	for _, tc := range []struct{ method, path, match string }{
		{"PUT", "/alice/demo", "reconcile_error"}, {"GET", "", "alice/demo"}, {"POST", "/alice/demo/reconcile", "标签修复失败"}} {
		req := httptest.NewRequest(tc.method, "/_ext/dispatch/api/v1/admin/repos"+tc.path, strings.NewReader(`{"enabled":true,"enable_label_guard":true}`))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), tc.match) || (tc.method != "POST" && rec.Code != 200) {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest("PUT", "/", nil)
	req.Header.Set("Origin", "https://git.example.com")
	if server.CheckSameOrigin(req) == nil {
		t.Fatal("accepted foreign origin")
	}
}

func TestAuthentication(t *testing.T) {
	var probes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/repos/search" {
			w.Write([]byte(`{"ok":true,"data":[]}`))
			return
		}
		probes.Add(1)
		token, cookie := r.Header.Get("Authorization"), r.Header.Get("Cookie")
		if token != "" && token != "Bearer member" && token != "Bearer admin" {
			t.Error("unexpected authorization credential")
		}
		switch r.URL.Path {
		case "/api/v1/user", "/api/v1/repos/alice/demo":
			if cookie != "" || token == "" {
				t.Error("expected only caller authorization")
			}
			if r.URL.Path == "/api/v1/user" {
				json.NewEncoder(w).Encode(map[string]any{"login": "alice", "is_admin": token == "Bearer admin"})
				return
			}
			w.WriteHeader(404)
		case "/user/settings", "/-/admin", "/admin", "/alice/demo":
			if token != "" {
				t.Error("unexpected authorization on web probe")
			}
			if r.URL.Path == "/alice/demo" || cookie == "" {
				http.Redirect(w, r, "/user/login", 302)
				return
			}
			switch r.URL.Path {
			case "/-/admin":
				switch cookie {
				case "session=admin":
				case "session=legacy", "session=missing":
					w.WriteHeader(404)
				default:
					w.WriteHeader(403)
				}
			case "/admin":
				if cookie == "session=missing" {
					w.WriteHeader(404)
				} else if cookie != "session=legacy" {
					t.Error("unexpected legacy admin probe")
					w.WriteHeader(500)
				}
			}
		default:
			t.Error("unexpected upstream request or redirect")
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	h := testHandler(t, srv.URL, false)
	check := func(method, path, cookie, token string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, "/_ext/dispatch/api/v1/"+path, strings.NewReader(`{"owner":"alice","repo":"demo","issue":1,"depends_on":2}`))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Authorization", token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s %s: got %d want %d", method, path, rec.Code, want)
		}
	}
	for method, path := range map[string]string{"GET": "admin/repos", "PUT": "admin/repos/alice/demo", "POST": "admin/repos/alice/demo/reconcile"} {
		check(method, path, "", "", 401)
		check(method, path, "session=member", "", 403)
		check(method, path, "session=admin", "Bearer member", 403)
	}
	check("GET", "admin/repos", "session=admin", "", 200)
	check("GET", "admin/repos", "session=legacy", "", 200)
	check("GET", "admin/repos", "session=missing", "", 403)
	check("GET", "admin/repos", "", "Bearer admin", 200)
	before := probes.Load()
	for _, endpoint := range []string{"dag", "ready", "repo-status"} {
		path := endpoint + "?owner=alice&repo=demo&project=1&refresh=1"
		check("GET", path, "", "", 401)
		check("GET", path, "session=member", "", 403)
		check("GET", path, "", "Bearer member", 403)
	}
	if probes.Load()-before != 3 {
		t.Error("expected one repository probe per credential")
	}
	check("POST", "dependencies", "", "", 401)
	check("POST", "dependencies", "session=member", "", 403)
	check("POST", "dependencies", "", "Bearer member", 403)
}

func TestArchiveTransfer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/org/old-name":
			w.Write([]byte(`{"id":42,"full_name":"org/old-name"}`))
		case "/api/v1/repos/other/new-name", "/api/v1/repositories/42":
			w.Write([]byte(`{"id":42,"full_name":"other/new-name"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := repoHandler(t, srv.URL)
	for _, resource := range []string{"rulings", "dispatches"} {
		path := "/_ext/dispatch/api/v1/" + resource
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(`{"owner":"org","repo":"old-name","title":"test"}`)))
		if w.Code != 201 || !strings.Contains(w.Body.String(), `"repo_id":42`) {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, suffix := range []string{"?owner=other&repo=new-name", "?repo_id=42", "/1"} {
			w = httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path+suffix, nil))
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"repo":"new-name"`) {
				t.Fatal(path+suffix, w.Code, w.Body.String())
			}
		}
	}
}

func TestSubroutes(t *testing.T) {
	h := server.NewHandler(config.Config{BasePath: "/_ext/dispatch"}, fstest.MapFS{"index.html": {Data: []byte(`<head><script src="./assets/app.js"></script></head>`)}, "assets/app.js": {Data: []byte("script")}})
	for _, page := range []string{"overview", "dag", "rulings", "dispatches", "runners", "settings", "admin", "runners/", "nested/path", "assets/app.js", "assets/missing", "api/missing"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/_ext/dispatch/"+page, nil))
		switch page {
		case "assets/missing", "api/missing":
			if w.Code != 404 {
				t.Fatal(page, w.Code)
			}
		case "assets/app.js":
			if w.Body.String() != "script" {
				t.Fatal(w.Body)
			}
		default:
			if !strings.Contains(w.Body.String(), "/_ext/dispatch/") {
				t.Fatal(page, w.Body)
			}
		}
	}
}

func TestProxyFallback(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.Path)) }))
	defer upstream.Close()
	h := server.NewHandler(config.Config{BasePath: "/ext", GiteaBaseURL: upstream.URL}, nil)
	for _, path := range []string{"/", "/admin", "/api/v1/user", "/extra", "/ext/embed.js"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if path == "/ext/embed.js" {
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Content-Type") != "application/javascript; charset=utf-8" || !strings.Contains(w.Body.String(), "translateScopedLabels") {
				t.Fatal("missing embed script or headers")
			}
		} else if w.Body.String() != path {
			t.Errorf("fallback failed for %s", path)
		}
	}
}
