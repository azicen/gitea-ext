package domain

import (
	"context"
	"encoding/json"
	"gitea-ext/module/dag/infras"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitea-ext/pkg/gitea"
)

func TestBuildGraphStatuses(t *testing.T) {
	issues := []gitea.Issue{
		{Number: 1, Title: "T1", State: "closed", HTMLURL: "https://git.example.com/alice/demo/issues/1", Milestone: &gitea.Milestone{Title: "REQ-000"}},
		{Number: 2, Title: "T2", State: "open", Milestone: &gitea.Milestone{Title: "REQ-000"}},
		{Number: 3, Title: "T3", State: "open", Milestone: &gitea.Milestone{Title: "REQ-001"}},
		{Number: 4, Title: "T4", State: "open", Milestone: &gitea.Milestone{Title: "REQ-001"}},
		{Number: 5, Title: "T5", State: "open", Labels: []gitea.Label{{Name: "status:blocked"}}, Milestone: &gitea.Milestone{Title: "REQ-001"}},
		{Number: 6, Title: "T6", State: "open", Milestone: &gitea.Milestone{Title: "REQ-002"}},
	}
	deps := map[int64][]gitea.Issue{
		2: {{Number: 1}}, // T1 closed -> ready
		3: {{Number: 1}}, // col In Progress -> doing
		4: {{Number: 3}}, // T3 open -> todo
		5: {{Number: 1}}, // label status:blocked -> blocked
		6: {{Number: 1}}, // col Blocked -> blocked
	}
	cols := map[int64]string{
		1: "Done",
		2: "To Do",
		3: "In Progress",
		4: "To Do",
		5: "To Do",
		6: "Blocked",
	}

	g := BuildGraph("alice", "demo", 2, "https://git.example.com", issues, deps, cols, time.Unix(0, 0).UTC())

	if g.HasCycle {
		t.Fatalf("expected no cycle, got %v", g.CycleNodes)
	}
	if g.Summary.Total != 6 || g.Summary.Done != 1 || g.Summary.Ready != 1 || g.Summary.Doing != 1 || g.Summary.Todo != 1 || g.Summary.Blocked != 2 {
		t.Fatalf("unexpected summary: %+v", g.Summary)
	}
	if len(g.Edges) != 5 {
		t.Fatalf("expected 5 edges, got %d", len(g.Edges))
	}

	statusOf := make(map[int64]NodeStatus)
	for _, n := range g.Nodes {
		statusOf[n.Number] = n.Status
	}
	want := map[int64]NodeStatus{
		1: StatusDone,
		2: StatusReady,
		3: StatusDoing,
		4: StatusTodo,
		5: StatusBlocked,
		6: StatusBlocked,
	}
	if statusOf[1] != StatusDone || g.Nodes[0].HTMLURL != "https://git.example.com/alice/demo/issues/1" {
		t.Fatalf("expected public html_url override, got %q", g.Nodes[0].HTMLURL)
	}
	for num, ws := range want {
		if statusOf[num] != ws {
			t.Errorf("issue #%d status = %s, want %s", num, statusOf[num], ws)
		}
	}
}

func TestBuildGraphDetectsCycle(t *testing.T) {
	issues := []gitea.Issue{
		{Number: 1, Title: "A", State: "open"},
		{Number: 2, Title: "B", State: "open"},
		{Number: 3, Title: "C", State: "closed"},
	}
	deps := map[int64][]gitea.Issue{
		1: {{Number: 2}},
		2: {{Number: 1}},
	}
	g := BuildGraph("o", "r", 0, "", issues, deps, nil, time.Now())
	if !g.HasCycle {
		t.Fatal("expected cycle to be detected")
	}
	if len(g.CycleNodes) != 2 || g.CycleNodes[0] != 1 || g.CycleNodes[1] != 2 {
		t.Fatalf("unexpected cycle nodes: %v", g.CycleNodes)
	}
}

func TestServiceCacheAndInvalidate(t *testing.T) {
	var issueCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/repos/alice/demo/issues":
			issueCalls.Add(1)
			_ = json.NewEncoder(w).Encode([]gitea.Issue{
				{Number: 1, Title: "T1", State: "closed"},
				{Number: 2, Title: "T2", State: "open"},
			})
		case r.URL.Path == "/api/v1/repos/alice/demo/issues/1/dependencies":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{})
		case r.URL.Path == "/api/v1/repos/alice/demo/issues/2/dependencies":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{{Number: 1}})
		case r.URL.Path == "/api/v1/repos/alice/demo/projects":
			q := r.URL.Query()
			if q.Get("state") != "all" || q.Get("limit") != "50" || q.Get("page") != "1" {
				t.Errorf("unexpected projects query %v", q)
			}
			_ = json.NewEncoder(w).Encode([]gitea.Project{{ID: 2, Title: "B"}, {ID: 1, Title: "A"}})
		case r.URL.Path == "/api/v1/repos/alice/demo/projects/1/columns":
			_ = json.NewEncoder(w).Encode([]gitea.ProjectColumn{{ID: 12, Title: "Doing"}})
		case r.URL.Path == "/api/v1/repos/alice/demo/projects/1/columns/12/issues":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{{Number: 2}})
		case r.URL.Path == "/api/v1/repos/alice/demo/projects/2/columns":
			_ = json.NewEncoder(w).Encode([]gitea.ProjectColumn{
				{ID: 10, Title: "Done"},
				{ID: 11, Title: "To Do"},
			})
		case r.URL.Path == "/api/v1/repos/alice/demo/projects/2/columns/10/issues":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{{Number: 1}})
		case r.URL.Path == "/api/v1/repos/alice/demo/projects/2/columns/11/issues":
			_ = json.NewEncoder(w).Encode([]gitea.Issue{{Number: 2}})
		default:
			if strings.HasPrefix(r.URL.Path, "/api/v1/") {
				http.NotFound(w, r)
				return
			}
		}
	}))
	defer srv.Close()

	client := gitea.NewClient(srv.URL, "https://git.example.com", "test-token")
	assignments, err := client.AllProjectAssignments(context.Background(), "alice", "demo", gitea.AuthHeaders{})
	if err != nil || assignments.PrimaryProject[2].ID != 1 || assignments.ByProject[2][2] != "To Do" {
		t.Fatalf("assignments: %+v, %v", assignments, err)
	}
	svc := NewService(infras.Repository{Client: client}, time.Minute)

	// First call populates cache.
	if _, err := svc.GetGraph(context.Background(), "alice", "demo", 2, "repo", false, gitea.AuthHeaders{}); err != nil {
		t.Fatalf("first GetGraph failed: %v", err)
	}
	// Second call hits cache.
	ready, err := svc.GetReady(context.Background(), "alice", "demo", 2, "repo", false, gitea.AuthHeaders{})
	if err != nil {
		t.Fatalf("GetReady failed: %v", err)
	}
	if ready.Count != 1 || ready.Items[0].Number != 2 || ready.Items[0].ProjectID != 2 {
		t.Fatalf("unexpected ready response: %+v", ready)
	}
	if got := issueCalls.Load(); got != 1 {
		t.Fatalf("expected 1 upstream issue call (cached), got %d", got)
	}

	project, err := svc.GetGraph(context.Background(), "alice", "demo", 2, "project", false, gitea.AuthHeaders{})
	if err != nil || project.Scope != "project" || issueCalls.Load() != 2 {
		t.Fatal("scope cache collision", err)
	}
	// Invalidate forces refresh.
	if removed := svc.InvalidateRepo("alice", "demo"); removed != 2 {
		t.Fatalf("expected 2 removed cache entry, got %d", removed)
	}
	if _, err := svc.GetGraph(context.Background(), "alice", "demo", 2, "repo", false, gitea.AuthHeaders{}); err != nil {
		t.Fatalf("post-invalidate GetGraph failed: %v", err)
	}
	if got := issueCalls.Load(); got != 3 {
		t.Fatalf("expected 3 upstream issue calls after invalidate, got %d", got)
	}
}

func TestProjectBoundary(t *testing.T) {
	issues := []gitea.Issue{{Number: 1}, {Number: 2}, {Number: 3}, {Number: 4}, {Number: 5}}
	deps := map[int64][]gitea.Issue{2: {{Number: 1}}, 3: {{Number: 2}}, 4: {{Number: 3}, {Number: 2}}, 5: {{Number: 4}}}
	a := gitea.ProjectAssignments{Projects: []gitea.Project{{ID: 1, Title: "A"}, {ID: 2, Title: "B"}}, ByProject: map[int64]map[int64]string{1: {2: "", 3: "", 4: ""}, 2: {3: "Todo"}}}
	g := BuildGraphWithProjects("alice", "demo", 2, "project", "", issues, deps, a, time.Now())
	if len(g.Nodes) != 3 || len(g.Edges) != 2 || g.ExternalCount != 2 || g.Summary != (Summary{Total: 1, Todo: 1}) {
		t.Fatalf("%+v", g)
	}
	up, local, down := g.Nodes[0], g.Nodes[1], g.Nodes[2]
	if !up.External || up.ProjectID != 1 || up.ProjectTitle != "A" || up.HiddenUpstream != 1 || up.HiddenDownstream != 0 || local.ProjectID != 2 || local.Status != StatusTodo || !down.External || down.HiddenDownstream != 1 || down.HiddenUpstream != 0 {
		t.Fatalf("%+v", g.Nodes)
	}
}

func TestManagedStatus(t *testing.T) {
	it := gitea.Issue{Number: 1, State: "open"}
	for _, tc := range []struct {
		labels []string
		col    string
		want   NodeStatus
	}{
		{[]string{" Status/Doing ", "blocked"}, "阻塞", StatusDoing},
		{[]string{"status/doing", "STATUS/BLOCKED", "doing"}, "进行中", StatusBlocked},
		{[]string{"status:doing"}, "", StatusDoing},
	} {
		if got := computeStatus(it, tc.labels, tc.col, nil, nil); got != tc.want {
			t.Error(got)
		}
	}
	a := gitea.ProjectAssignments{ByProject: map[int64]map[int64]string{2: {1: "In Progress"}}}
	g := BuildGraphWithProjects("alice", "demo", 0, "repo", "https://git.example.com", []gitea.Issue{it}, nil, a, time.Now())
	if len(g.Nodes) != 1 || g.Nodes[0].Column != "In Progress" || g.Nodes[0].Status != StatusDoing {
		t.Fatal(g.Nodes)
	}
}
