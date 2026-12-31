package dag

import (
	"context"
	"encoding/json"
	"gitea-ext/internal/gitea"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManagedRepos(t *testing.T) {
	for _, topic := range []string{"activity-network-diagram", "ACTIVITY-NETWORK-DIAGRAM", "activity-network-diagram-extra"} {
		t.Run(topic, func(t *testing.T) {
			want := DefaultManagedLabels()
			var labels []gitea.Label
			reads := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				out := json.NewEncoder(w)
				switch r.Method + " " + r.URL.Path {
				case "GET /api/v1/repos/search":
					if r.URL.Query().Get("topic") != "true" || r.URL.Query().Get("q") != "activity-network-diagram" {
						t.Error(r.URL)
					}
					w.Write([]byte(`{"ok":true,"data":[{"name":"demo","full_name":"alice/demo","owner":{"login":"alice"}}]}`))
				case "GET /api/v1/repos/alice/demo/topics":
					out.Encode(map[string][]string{"topics": {topic}})
				case "GET /api/v1/repos/alice/demo/labels":
					reads++
					out.Encode(labels)
				case "POST /api/v1/repos/alice/demo/labels", "PATCH /api/v1/repos/alice/demo/labels/1", "PATCH /api/v1/repos/alice/demo/labels/2":
					var opt gitea.CreateLabelOption
					if err := json.NewDecoder(r.Body).Decode(&opt); err != nil {
						t.Error(err)
					}
					i := 0
					if opt.Name == "status/blocked" {
						i = 1
					}
					if opt != want[i] || !opt.Exclusive {
						t.Error(opt)
					}
					if r.Method == "POST" {
						labels = append(labels, gitea.Label{})
					} else if r.URL.Path != "/api/v1/repos/alice/demo/labels/"+[]string{"1", "2"}[i] {
						t.Error(r.URL)
					}
					labels[i] = gitea.Label{ID: int64(i + 1), Name: opt.Name, Color: opt.Color, Description: opt.Description, Exclusive: opt.Exclusive}
					out.Encode(labels[i])
				default:
					t.Error(r.URL)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			s := NewService(gitea.NewClient(srv.URL, srv.URL, "token"), time.Minute).WithManagedTopic(" Activity-Network-Diagram ")
			ctx := context.Background()
			created, updated, err := s.ReconcileAllManagedRepos(ctx)
			if err != nil || updated != 0 {
				t.Fatal(updated, err)
			}
			if topic == "activity-network-diagram-extra" {
				if reads != 0 || created != 0 || len(labels) != 0 {
					t.Fatal("disabled repository accessed")
				}
				return
			}
			if created != 2 || len(labels) != 2 {
				t.Fatal(created, labels)
			}
			run := func(force bool) ReconcileResult {
				res, err := s.ReconcileRepoLabels(ctx, "alice", "demo", force, gitea.AuthHeaders{})
				if err != nil || !res.Enabled {
					t.Fatal(res, err)
				}
				return res
			}
			s.InvalidateRepo("alice", "demo")
			if !run(false).Skipped || reads != 1 {
				t.Fatal("cooldown lost")
			}
			labels[0].Exclusive = false
			labels[1].IsArchived = true
			if run(true).Updated != 2 {
				t.Fatal("flags")
			}
			labels[0].Color = "000000"
			labels[1].Description = ""
			if run(true).Updated != 2 {
				t.Fatal("metadata")
			}
			labels[0].Color = "0969DA"
			if run(true).Updated != 0 {
				t.Fatal("color normalization")
			}
		})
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
