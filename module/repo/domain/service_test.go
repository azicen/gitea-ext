package domain_test

import (
	"context"
	"encoding/json"
	. "gitea-ext/module/repo/domain"
	"gitea-ext/module/repo/infras"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/gorm"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManagedRepos(t *testing.T) {
	for _, topic := range []string{"activitynetworkdiagram", "ACTIVITYNETWORKDIAGRAM", "activitynetworkdiagram-extra"} {
		t.Run(topic, func(t *testing.T) {
			want := DefaultManagedLabels()
			var labels []gitea.Label
			reads := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				out := json.NewEncoder(w)
				switch r.Method + " " + r.URL.Path {
				case "GET /api/v1/repos/search":
					if r.URL.Query().Get("topic") != "true" || r.URL.Query().Get("q") != "activitynetworkdiagram" {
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
			s := NewService(database(t), gitea.NewClient(srv.URL, srv.URL, "token"), time.Minute, " ActivityNetworkDiagram ")
			ctx := context.Background()
			created, updated, err := s.ReconcileAllManagedRepos(ctx)
			if err != nil || updated != 0 {
				t.Fatal(updated, err)
			}
			if topic == "activitynetworkdiagram-extra" {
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

func database(t *testing.T) ConfigRepository {
	db, e := gorm.Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { gorm.Close(db) })
	if e = infras.AutoMigrate(db); e != nil {
		t.Fatal(e)
	}
	return infras.NewRepository(db)
}

type fake struct {
	GiteaGateway
	reads int
	refs  []gitea.RepoRef
}

func (*fake) HasStaticToken() bool { return true }
func (*fake) ListRepoTopics(context.Context, string, string, gitea.AuthHeaders) ([]string, error) {
	return []string{"ACTIVITYNETWORKDIAGRAM"}, nil
}

func (f *fake) ListAccessibleRepos(context.Context, gitea.AuthHeaders) ([]gitea.RepoRef, error) {
	return f.refs, nil
}

func (*fake) SearchReposByTopic(context.Context, string, gitea.AuthHeaders) ([]gitea.RepoRef, error) {
	return []gitea.RepoRef{{Owner: "Alice", Name: "Demo"}}, nil
}

func (f *fake) ListLabels(context.Context, string, string, gitea.AuthHeaders) ([]gitea.Label, error) {
	f.reads++
	return nil, nil
}

func (*fake) CreateLabel(context.Context, string, string, gitea.CreateLabelOption, gitea.AuthHeaders) (gitea.Label, error) {
	return gitea.Label{}, nil
}

func TestOverrides(t *testing.T) {
	g := &fake{refs: []gitea.RepoRef{{Owner: "alice", Name: "demo"}}}
	s := NewService(database(t), g, time.Minute, "activitynetworkdiagram")
	ctx := context.Background()
	a := gitea.AuthHeaders{}
	status := func() RepoStatus {
		st, e := s.GetRepoStatus(ctx, "alice", "demo", false, a)
		if e != nil {
			t.Fatal(e)
		}
		return st
	}
	if st := status(); !st.Enabled || st.Source != "topic" {
		t.Fatal(st)
	}
	list := func(source string) {
		items, e := s.ListManagedRepos(ctx, a)
		if e != nil || len(items) != 1 || items[0].Source != source {
			t.Fatal(items, e)
		}
	}
	list("topic")
	cfg := RepoConfig{Owner: " Alice ", Repo: "Demo"}
	save := func() {
		if _, _, e := s.SaveConfig(ctx, cfg, a); e != nil {
			t.Fatal(e)
		}
	}
	save()
	if st := status(); st.Enabled || st.Source != "db" {
		t.Fatal(st)
	}
	g.refs = nil
	list("db")
	cfg.Enabled = true
	save()
	if _, _, e := s.ReconcileAllManagedRepos(ctx); e != nil || g.reads != 0 {
		t.Fatal(g.reads, e)
	}
	cfg.EnableLabelGuard = true
	save()
	created, _, e := s.ReconcileAllManagedRepos(ctx)
	if e != nil || created != 2 || g.reads != 2 {
		t.Fatal(created, g.reads, e)
	}
}
