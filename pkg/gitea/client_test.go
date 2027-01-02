package gitea

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEditIssueState(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/repos/a/b/issues/7" ||
			json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["state"] != "closed" {
			t.Error(r.Method, r.URL, body)
		}
		json.NewEncoder(w).Encode(Issue{ID: 42, Number: 7, State: "closed"})
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL, srv.URL, "token").EditIssueState(t.Context(), "a", "b", 7, "closed", AuthHeaders{})
	if err != nil || got.ID != 42 || got.Number != 7 || got.State != "closed" {
		t.Fatal(got, err)
	}
}

func TestAddIssueLabels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string][]int64
		if r.Method != "POST" || r.URL.Path != "/api/v1/repos/a/b/issues/7/labels" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || len(body["labels"]) != 2 || body["labels"][0] != 3 || body["labels"][1] != 5 {
			t.Error(r.Method, r.URL, body)
		}
		json.NewEncoder(w).Encode([]Label{{ID: 3}, {ID: 5}})
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL, srv.URL, "token").AddIssueLabels(t.Context(), "a", "b", 7, []int64{3, 5}, AuthHeaders{})
	if err != nil || len(got) != 2 || got[1].ID != 5 {
		t.Fatal(got, err)
	}
}

func TestAccessiblePagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/search" || r.URL.Query().Get("limit") != "50" {
			t.Error(r.URL)
		}
		var data []map[string]string
		switch r.URL.Query().Get("page") {
		case "1":
			for range 50 {
				data = append(data, map[string]string{"full_name": "alice/demo"})
			}
		case "2":
			data = append(data, map[string]string{"full_name": strings.ToUpper("alice/demo")})
		default:
			t.Error(r.URL)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	}))
	defer srv.Close()
	rows, e := NewClient(srv.URL, srv.URL, "token").ListAccessibleRepos(t.Context(), AuthHeaders{})
	if e != nil || len(rows) != 1 || rows[0].FullName != "alice/demo" {
		t.Fatal(rows, e)
	}
}

func TestRemoveIssueLabel(t *testing.T) {
	for _, code := range []int{204, 404, 403} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "DELETE" || r.URL.Path != "/api/v1/repos/a/b/issues/7/labels/9" {
				t.Error(r.Method, r.URL)
			}
			w.WriteHeader(code)
		}))
		err := NewClient(srv.URL, srv.URL, "token").RemoveIssueLabel(t.Context(), "a", "b", 7, 9, AuthHeaders{})
		srv.Close()
		if (code == 403) != (err != nil) {
			t.Fatal(code, err)
		}
	}
}

func TestRunnerAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /api/v1/repos/a/b":
			w.Write([]byte(`{"default_branch":"main","clone_url":"url"}`))
		case "GET /api/v1/repos/a/b/pulls?state=open&limit=50":
			w.Write([]byte(`[{"number":9,"head":{"ref":"topic"}}]`))
		case "POST /api/v1/repos/a/b/pulls", "POST /api/v1/repos/a/b/issues/8/comments":
			var m map[string]string
			if json.NewDecoder(r.Body).Decode(&m) != nil || m["body"] != "message" {
				t.Error("bad body")
			}
			w.Write([]byte(`{"html_url":"link"}`))
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, srv.URL, "")
	a := AuthHeaders{}
	ctx := t.Context()
	if v, e := c.GetRepo(ctx, "a", "b", a); e != nil || v.DefaultBranch != "main" || v.CloneURL != "url" {
		t.Fatal(v, e)
	}
	if p, e := c.FindOpenPullRequest(ctx, "a", "b", "topic", a); e != nil || p == nil || p.Number != 9 {
		t.Fatal(p, e)
	}
	if p, e := c.FindOpenPullRequest(ctx, "a", "b", "other", a); e != nil || p != nil {
		t.Fatal(p, e)
	}
	if p, e := c.CreatePullRequest(ctx, "a", "b", CreatePullRequestOption{Body: "message"}, a); e != nil || p.HTMLURL != "link" {
		t.Fatal(p, e)
	}
	if e := c.CreateIssueComment(ctx, "a", "b", 8, "message", a); e != nil {
		t.Fatal(e)
	}
}

func TestListUsers(t *testing.T) {
	t.Run("admin includes bots first", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.RequestURI() != "/api/v1/admin/users?limit=100" {
				t.Error(r.URL)
			}
			w.Write([]byte(`[{"username":"a","full_name":"A","id":1,"type":"User"},{"login":"z","type":"Bot"}]`))
		}))
		defer srv.Close()
		u, err := NewClient(srv.URL, srv.URL, "").ListUsers(t.Context(), AuthHeaders{})
		if err != nil || len(u) != 2 || u[0].Username != "z" || u[0].Type != "Bot" || u[1].Username != "a" || u[1].ID != 1 {
			t.Fatal(u, err)
		}
	})
	t.Run("fallback to users search", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.RequestURI() {
			case "/api/v1/admin/users?limit=100":
				w.WriteHeader(http.StatusForbidden)
			case "/api/v1/users/search?limit=100":
				w.Write([]byte(`{"ok":true,"data":[{"login":"z"},{"username":"a","login":"b","full_name":"A","id":1}]}`))
			default:
				t.Error(r.URL)
			}
		}))
		defer srv.Close()
		u, err := NewClient(srv.URL, srv.URL, "").ListUsers(t.Context(), AuthHeaders{})
		if err != nil || len(u) != 2 || u[0].Username != "a" || u[0].FullName != "A" || u[0].ID != 1 || u[1].Username != "z" {
			t.Fatal(u, err)
		}
	})
}

func TestPullRequestQuality(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method == "POST" && json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid JSON")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/repos/a/b/pulls/1":
			w.Write([]byte(`{"number":1,"state":"open","title":"task","mergeable":true,"head":{"ref":"topic","sha":"abc"},"base":{"ref":"main"},"html_url":"link","merge_commit_sha":"def"}`))
		case "GET /api/v1/repos/a/b/commits/abc/status":
			w.Write([]byte(`{"state":"success","total_count":1,"statuses":[{"context":"ci"}]}`))
		case "POST /api/v1/repos/a/b/pulls/1/reviews":
			if len(body) != 2 || body["event"] != "APPROVED" || body["body"] != "ok" {
				t.Error(body)
			}
		case "POST /api/v1/repos/a/b/pulls/1/merge":
			if len(body) != 3 || body["Do"] != "squash" || body["merge_title_field"] != "task" || body["delete_branch_after_merge"] != true {
				t.Error(body)
			}
			w.WriteHeader(204)
		case "POST /api/v1/repos/a/b/pulls/2/merge":
			w.WriteHeader(405)
		case "POST /api/v1/repos/a/b/pulls/3/merge":
			w.WriteHeader(409)
		case "POST /api/v1/repos/a/b/pulls/4/merge":
			w.WriteHeader(500)
		default:
			t.Error(r.Method, r.URL)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "", "token")
	ctx := t.Context()
	p, e := c.GetPullRequest(ctx, "a", "b", 1)
	if e != nil || p.Number != 1 || p.HeadSHA != "abc" || p.HeadRef != "topic" || p.BaseRef != "main" || p.Mergeable == nil || !*p.Mergeable || p.HTMLURL != "link" {
		t.Fatal(p, e)
	}
	status, e := c.GetCombinedCommitStatus(ctx, "a", "b", "abc")
	if e != nil || status.State != "success" || status.TotalCount != 1 || len(status.Statuses) != 1 {
		t.Fatal(status, e)
	}
	if e = c.CreatePullRequestReview(ctx, "a", "b", 1, "APPROVED", "ok"); e != nil {
		t.Fatal(e)
	}
	for n := int64(1); n <= 4; n++ {
		merged, conflict, sha, e := c.MergePullRequest(ctx, "a", "b", n, "squash", "task")
		if merged != (n == 1) || conflict != (n == 2 || n == 3) || (e != nil) != (n == 4) || (n == 1 && sha != "def") || (n != 1 && sha != "") {
			t.Fatal(n, merged, conflict, sha, e)
		}
	}
}

func TestGetRepoByID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/repositories/42" {
			t.Error(r.Method, r.URL)
		}
		w.Write([]byte(`{"id":42,"name":"demo","full_name":"org/demo","owner":{"username":"org"},"default_branch":"main","clone_url":"clone"}`))
	}))
	defer srv.Close()
	v, err := NewClient(srv.URL, srv.URL, "token").GetRepoByID(t.Context(), 42, AuthHeaders{})
	if err != nil || v.ID != 42 || v.Name != "demo" || v.Owner.Username != "org" || v.FullName != "org/demo" || v.DefaultBranch != "main" || v.CloneURL != "clone" {
		t.Fatal(v, err)
	}
}

func TestGetUserByToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/user" || r.Header.Get("Authorization") != "token supplied" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"login": "bot"})
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "", "static")
	user, err := client.GetUserByToken(t.Context(), "supplied")
	if err != nil || user.Username != "bot" || client.token != "static" {
		t.Fatal("unexpected authentication result")
	}
	if _, err := client.GetUserByToken(t.Context(), "invalid"); err == nil {
		t.Fatal("expected rejection")
	}
}
