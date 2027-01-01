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
)

func TestManagedRepos(t *testing.T) {
	want := DefaultManagedLabels()
	var labels []gitea.Label
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := json.NewEncoder(w)
		switch r.Method + " " + r.URL.Path {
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
	db := database(t)
	if _, err := db.Upsert(context.Background(), RepoConfig{Owner: "alice", Repo: "demo", Enabled: true, EnableLabelGuard: true}); err != nil {
		t.Fatal(err)
	}
	s := NewService(db, gitea.NewClient(srv.URL, srv.URL, "token"))
	ctx := context.Background()
	created, updated, err := s.ReconcileAllManagedRepos(ctx)
	if err != nil || updated != 0 {
		t.Fatal(updated, err)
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
}

func database(t *testing.T) ConfigRepository {
	db, e := gorm.Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { gorm.Close(db) })
	return infras.NewRepository(db)
}

type fake struct {
	GiteaGateway
	reads int
	refs  []gitea.RepoRef
}

func (*fake) HasStaticToken() bool { return true }
func (f *fake) ListAccessibleRepos(context.Context, gitea.AuthHeaders) ([]gitea.RepoRef, error) {
	return f.refs, nil
}

func (f *fake) ListLabels(context.Context, string, string, gitea.AuthHeaders) ([]gitea.Label, error) {
	f.reads++
	return nil, nil
}

func (*fake) CreateLabel(context.Context, string, string, gitea.CreateLabelOption, gitea.AuthHeaders) (gitea.Label, error) {
	return gitea.Label{}, nil
}

func TestDatabaseSwitches(t *testing.T) {
	g := &fake{refs: []gitea.RepoRef{{Owner: "alice", Name: "demo"}}}
	s := NewService(database(t), g)
	ctx := context.Background()
	a := gitea.AuthHeaders{}
	status := func() RepoStatus {
		st, e := s.GetRepoStatus(ctx, "alice", "demo")
		if e != nil {
			t.Fatal(e)
		}
		return st
	}
	if st := status(); st.Enabled || st.Config != (RepoConfig{Owner: "alice", Repo: "demo"}) {
		t.Fatal(st)
	}
	list := func(enabled bool) {
		items, e := s.ListManagedRepos(ctx, a)
		if e != nil || len(items) != 1 || items[0].Enabled != enabled {
			t.Fatal(items, e)
		}
	}
	list(false)
	cfg := RepoConfig{Owner: " Alice ", Repo: "Demo"}
	save := func() {
		if _, _, e := s.SaveConfig(ctx, cfg, a); e != nil {
			t.Fatal(e)
		}
	}
	save()
	if st := status(); st.Enabled {
		t.Fatal(st)
	}
	g.refs = nil
	list(false)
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
