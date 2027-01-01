package domain_test

import (
	"context"
	"encoding/json"
	"fmt"
	. "gitea-ext/module/repo/domain"
	"gitea-ext/module/repo/infras"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/gorm"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func TestManagedRepos(t *testing.T) {
	want := DefaultManagedLabels()
	if len(want) != 8 {
		t.Fatal(want)
	}
	var labels []gitea.Label
	issues := []gitea.Issue{
		{Number: 1, State: "closed"},
		{Number: 2, State: "open"},
		{Number: 3, State: "open"},
		{Number: 4, State: "open", Labels: []gitea.Label{{Name: "STATUS/Doing"}}},
		{Number: 5, State: "open", Labels: []gitea.Label{{Name: "status/blocked"}}},
		{Number: 6, State: "open", Labels: []gitea.Label{{Name: "status/done"}}},
	}
	writes := 0
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := json.NewEncoder(w)
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/repos/alice/demo", "GET /api/v1/repositories/42":
			out.Encode(gitea.Repository{ID: 42, FullName: "alice/demo"})
		case "GET /api/v1/repos/alice/demo/labels":
			reads++
			out.Encode(labels)
		case "POST /api/v1/repos/alice/demo/labels", "PATCH /api/v1/repos/alice/demo/labels/1", "PATCH /api/v1/repos/alice/demo/labels/2":
			var opt gitea.CreateLabelOption
			if err := json.NewDecoder(r.Body).Decode(&opt); err != nil {
				t.Error(err)
			}
			i := slices.Index(want, opt)
			if i < 0 {
				t.Error(opt)
				w.WriteHeader(400)
				return
			}
			if !opt.Exclusive {
				t.Error(opt)
			}
			if r.Method == "POST" {
				labels = append(labels, gitea.Label{})
			} else if r.URL.Path != "/api/v1/repos/alice/demo/labels/"+[]string{"1", "2"}[i] {
				t.Error(r.URL)
			}
			labels[i] = gitea.Label{ID: int64(i + 1), Name: opt.Name, Color: opt.Color, Description: opt.Description, Exclusive: opt.Exclusive}
			out.Encode(labels[i])
		case "GET /api/v1/repos/alice/demo/issues":
			out.Encode(issues)
		case "GET /api/v1/repos/alice/demo/projects":
			out.Encode([]gitea.Project{})
		case "GET /api/v1/repos/alice/demo/issues/3/dependencies":
			out.Encode([]gitea.Issue{{Number: 2}})
		default:
			if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/dependencies") {
				out.Encode([]gitea.Issue{})
				return
			}
			var num int
			if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/labels") {
				var body struct{ Labels []int64 }
				_, err := fmt.Sscanf(r.URL.Path, "/api/v1/repos/alice/demo/issues/%d/labels", &num)
				if err != nil || num < 1 || num > len(issues) || json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Labels) != 1 || body.Labels[0] < 1 || body.Labels[0] > 5 {
					t.Error(r.URL, body)
					w.WriteHeader(400)
					return
				}
				writes++
				issues[num-1].Labels = []gitea.Label{labels[body.Labels[0]-1]}
				out.Encode(issues[num-1].Labels)
				return
			}
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	db := database(t)
	if _, err := db.Save(context.Background(), RepoConfig{RepoID: 42, Owner: "alice", Repo: "demo", Enabled: true, EnableLabelGuard: true}); err != nil {
		t.Fatal(err)
	}
	s := NewService(db, gitea.NewClient(srv.URL, srv.URL, "token"))
	ctx := context.Background()
	callbacks := 0
	s.SetOnSynced(func(owner, repo string) { callbacks++ })
	created, updated, synced, err := s.ReconcileAllManagedRepos(ctx)
	if err != nil || updated != 0 {
		t.Fatal(updated, err)
	}
	if synced != 4 || writes != 4 || callbacks != 1 {
		t.Fatal(synced, writes, callbacks)
	}
	for i, name := range []string{"status/done", "status/ready", "status/todo", "STATUS/Doing", "status/blocked", "status/ready"} {
		if len(issues[i].Labels) != 1 || issues[i].Labels[0].Name != name {
			t.Fatal(issues[i])
		}
	}
	if created != 8 || len(labels) != 8 {
		t.Fatal(created, labels)
	}
	run := func(force bool) ReconcileResult {
		res, err := s.ReconcileRepoLabels(ctx, "alice", "demo", force, gitea.AuthHeaders{})
		if err != nil || !res.Enabled {
			t.Fatal(res, err)
		}
		return res
	}
	if err := s.RefreshRepository(ctx, 42, "alice", "demo"); err != nil {
		t.Fatal(err)
	}
	if !run(false).Skipped || reads != 1 {
		t.Fatal("cooldown lost")
	}
	writes = 0
	if res := run(true); res.Synced != 0 || writes != 0 || callbacks != 1 {
		t.Fatal(res, writes, callbacks)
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
	labels[0].Color = "1A7F37"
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
	edits []string
	reads int
	refs  []gitea.RepoRef
}

func (f *fake) EditIssueState(_ context.Context, owner, repo string, index int64, state string, _ gitea.AuthHeaders) (gitea.Issue, error) {
	f.edits = append(f.edits, fmt.Sprintf("%s/%s#%d %s", owner, repo, index, state))
	return gitea.Issue{Number: index, State: state}, nil
}

type guardConfig struct {
	ConfigRepository
	enabled bool
}

func (c guardConfig) GetByID(context.Context, int64) (*RepoConfig, bool, error) {
	return &RepoConfig{RepoID: 42, Owner: "alice", Repo: "demo", Enabled: true, EnableLabelGuard: c.enabled}, true, nil
}

func TestSyncIssueStateFromLabelsAsync(t *testing.T) {
	for _, tc := range []struct {
		state, label string
		guard        bool
		want         []string
	}{
		{"open", "status/done", true, []string{"alice/demo#7 closed"}},
		{"closed", "status/doing", true, []string{"alice/demo#7 open"}},
		{"closed", "status/done", true, nil},
		{"open", "status/doing", true, nil},
		{"open", "status/done", false, nil},
	} {
		t.Run(fmt.Sprintf("%s/%s/guard=%t", tc.state, tc.label, tc.guard), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &fake{}
				s := NewService(guardConfig{enabled: tc.guard}, g)
				s.SyncIssueStateFromLabelsAsync(42, "alice", "demo", 7, tc.state, []string{tc.label})
				synctest.Wait()
				if !slices.Equal(g.edits, tc.want) {
					t.Fatalf("edits = %v, want %v", g.edits, tc.want)
				}
			})
		})
	}
}

func (*fake) HasStaticToken() bool { return true }
func (f *fake) ListAccessibleRepos(context.Context, gitea.AuthHeaders) ([]gitea.RepoRef, error) {
	return f.refs, nil
}

func (f *fake) ListLabels(context.Context, string, string, gitea.AuthHeaders) ([]gitea.Label, error) {
	f.reads++
	return nil, nil
}

func (*fake) ListIssues(context.Context, string, string, gitea.AuthHeaders) ([]gitea.Issue, error) {
	return nil, nil
}

func (*fake) CreateLabel(context.Context, string, string, gitea.CreateLabelOption, gitea.AuthHeaders) (gitea.Label, error) {
	return gitea.Label{}, nil
}

func TestDatabaseSwitches(t *testing.T) {
	g := &fake{refs: []gitea.RepoRef{{ID: 42, Owner: "alice", Name: "demo"}}}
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
	if st := status(); st.Enabled || st.Config != (RepoConfig{RepoID: 42, Owner: st.Owner, Repo: st.Repo, AutoMerge: true, MaxReworkRounds: 3, MergeStyle: "squash"}) {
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
	if _, _, _, e := s.ReconcileAllManagedRepos(ctx); e != nil || g.reads != 0 {
		t.Fatal(g.reads, e)
	}
	cfg.EnableLabelGuard = true
	save()
	created, _, _, e := s.ReconcileAllManagedRepos(ctx)
	if e != nil || created != 8 || g.reads != 2 {
		t.Fatal(created, g.reads, e)
	}
}

func TestMergePolicy(t *testing.T) {
	cfg := RepoConfig{}
	if cfg.ValidatePolicy() != nil || cfg.MaxReworkRounds != 3 || cfg.MergeStyle != "squash" {
		t.Fatal(cfg)
	}
	for _, v := range []RepoConfig{{MaxReworkRounds: -1}, {MaxReworkRounds: 11}, {MergeStyle: "other"}} {
		if v.ValidatePolicy() == nil {
			t.Fatal(v)
		}
	}
	for _, style := range []string{"merge", "rebase", "squash"} {
		cfg := RepoConfig{MergeStyle: style, MaxReworkRounds: 10}
		if err := cfg.ValidatePolicy(); err != nil {
			t.Fatal(err)
		}
	}
}

func (*fake) GetRepo(_ context.Context, o, n string, _ gitea.AuthHeaders) (gitea.Repository, error) {
	return gitea.Repository{ID: 42, FullName: o + "/" + n}, nil
}

type renamedGateway struct{ *fake }

func (g renamedGateway) ListLabels(ctx context.Context, o, n string, a gitea.AuthHeaders) ([]gitea.Label, error) {
	if g.reads > 0 && (o != "other" || n != "new-name") {
		return nil, fmt.Errorf("stale repository %s/%s", o, n)
	}
	return g.fake.ListLabels(ctx, o, n, a)
}
func (renamedGateway) GetRepoByID(context.Context, int64, gitea.AuthHeaders) (gitea.Repository, error) {
	return gitea.Repository{ID: 42, FullName: "other/new-name"}, nil
}
func TestRename(t *testing.T) {
	ctx, db := t.Context(), database(t)
	gw := renamedGateway{&fake{}}
	s := NewService(db, gw)
	_, _, err := s.SaveConfig(ctx, RepoConfig{Owner: "org", Repo: "old-name", Enabled: true, EnableLabelGuard: true}, gitea.AuthHeaders{})
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.GetRepoStatus(ctx, "org", "new-name")
	if err != nil || !st.Enabled || st.RepoID != 42 || st.Config.Repo != "new-name" {
		t.Fatal(st, err)
	}
	if _, _, _, err := s.ReconcileAllManagedRepos(ctx); err != nil {
		t.Fatal(err)
	}
	c, ok, err := db.GetByID(ctx, 42)
	if err != nil || !ok || gw.reads != 2 || !c.Enabled || c.Owner != "other" || c.Repo != "new-name" {
		t.Fatal(c, err)
	}
}
