package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"gitea-ext/internal/config"
	"gitea-ext/internal/dag"
	"gitea-ext/internal/gitea"
)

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
				if r.Header.Get("Authorization") != "token tok" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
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

	cfg := config.Config{
		BasePath:       "/_ext/dag",
		GiteaBaseURL:   upstream.URL,
		GiteaPublicURL: "https://git.example.com",
		GiteaToken:     "tok",
		CacheTTL:       time.Minute,
	}
	client := gitea.NewClient(cfg.GiteaBaseURL, cfg.GiteaPublicURL, cfg.GiteaToken)
	svc := dag.NewService(client, cfg.CacheTTL)
	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>ok</html>")},
	}
	h := NewHandler(cfg, svc, staticFS)

	for _, endpoint := range []string{"dag", "ready"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/_ext/dag/api/v1/"+endpoint+"?owner=alice&repo=demo&scope=bad", nil))
		if rec.Code != 400 {
			t.Fatal(endpoint, rec.Code)
		}
	}
	scoped := httptest.NewRecorder()
	h.ServeHTTP(scoped, httptest.NewRequest("GET", "/_ext/dag/api/v1/ready?owner=alice&repo=demo&project=1&scope=project", nil))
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
			req := httptest.NewRequest(tc.method, origin+"/_ext/dag/api/v1/dependencies", strings.NewReader(tc.body))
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
	for _, p := range []string{"/healthz", "/_ext/dag/healthz"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
	}

	// 2. Base path without trailing slash redirects preserving query string.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/_ext/dag/?owner=alice&repo=demo" {
		t.Fatalf("redirect got %d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	// 3. Missing params returns 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag/api/v1/dag", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing params got %d, want 400", rec.Code)
	}

	// 4. DAG endpoint returns nodes & edges.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag/api/v1/dag?owner=alice&repo=demo", nil))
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
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ext/dag/api/v1/ready?owner=alice&repo=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ready endpoint got %d", rec.Code)
	}

	// 6. Webhook invalidation.
	body := []byte(`{"repository":{"full_name":"alice/demo","name":"demo","owner":{"login":"alice"}}}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_ext/dag/api/v1/webhook", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Static index served directly at "/" and "/_ext/dag/" without redirect loops.
	for _, p := range []string{"/", "/_ext/dag/"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "<html>ok</html>" {
			t.Fatalf("GET %s = %d body=%q, want 200", p, rec.Code, rec.Body.String())
		}
	}
}
func TestRepoStatus(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/alice/demo/topics" {
			t.Error(r.URL)
			w.WriteHeader(500)
			return
		}
		switch calls.Add(1) {
		case 1:
			w.Write([]byte(`{"topics":["activity-network-diagram-extra"]}`))
		case 2:
			w.Write([]byte(`{"topics":["ACTIVITY-NETWORK-DIAGRAM"]}`))
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	svc := dag.NewService(gitea.NewClient(srv.URL, srv.URL, "token"), time.Minute)
	h := NewHandler(config.Config{ManagedTopic: "activity-network-diagram"}, svc, fstest.MapFS{})
	for _, tc := range []struct {
		query   string
		status  int
		enabled bool
	}{
		{"", 400, false}, {"owner=..&repo=demo", 400, false}, {"owner=alice&repo=a%2Fb", 400, false},
		{"owner=alice&repo=demo", 200, false},
		{"owner=alice&repo=demo&refresh=yes", 200, true},
		{"owner=alice&repo=demo", 200, true},
		{"owner=alice&repo=demo&refresh=1", 403, false},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/repo-status?"+tc.query, nil))
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.query, w.Code)
		}
		if w.Code == 200 {
			var result struct {
				Enabled *bool
				Topic   string
			}
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Enabled == nil || *result.Enabled != tc.enabled || result.Topic != "activity-network-diagram" {
				t.Fatal(w.Body.String())
			}
		}
	}
}
