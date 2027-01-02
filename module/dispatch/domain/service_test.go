package domain_test

import (
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/module/dispatch/infras"
	repo "gitea-ext/module/repo/domain"
	configs "gitea-ext/module/repo/infras"
	"gitea-ext/pkg/gitea"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"gitea-ext/pkg/gorm"

	"slices"

	"testing"
	"time"
)

func TestLifecycle(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	s := domain.NewService(infras.NewRepository(db))
	ctx := t.Context()
	in := domain.CreateInput{Owner: "Alice", Repo: "Demo", Title: "test", IssueNumbers: []int64{4, 2, 4, 0, -1}, AgentName: "worker", PromptMD: "original", DurationMs: 10}
	v, err := s.Create(ctx, in)
	if err != nil || v.Owner != "alice" || v.Repo != "demo" || !slices.Equal(v.IssueNumbers, []int64{2, 4}) {
		t.Fatal(v, err)
	}
	other, err := s.Create(ctx, domain.CreateInput{Owner: "alice", Repo: "demo", Title: "second", IssueNumbers: []int64{4}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "running" || v.FinishedAt != nil || other.FinishedAt != nil {
		t.Fatal(v, other)
	}
	status, output, ms := "succeeded", "result", int64(0)
	v, err = s.Update(ctx, v.ID, domain.UpdateInput{Status: &status, OutputMD: &output, DurationMs: &ms})
	if err != nil || v.FinishedAt == nil || v.OutputMD != output || v.DurationMs != 0 || v.PromptMD != "original" {
		t.Fatal(v, err)
	}
	finished := *v.FinishedAt
	status = "blocked"
	v, err = s.Update(ctx, v.ID, domain.UpdateInput{Status: &status})
	if err != nil || !v.FinishedAt.Equal(finished) || v.OutputMD != output {
		t.Fatal(v, err)
	}
	for _, filter := range []domain.ListFilter{{IssueNumber: 2}, {Agent: "worker"}, {Status: "blocked"}} {
		filter.Owner, filter.Repo = "alice", "demo"
		items, err := s.List(ctx, filter)
		if err != nil || len(items) != 1 || items[0].ID != v.ID || !slices.Equal(items[0].IssueNumbers, []int64{2, 4}) {
			t.Fatal(items, err)
		}
	}
}

func TestAgentClaims(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	caps := []domain.RunnerHarness{{Name: "cli", Adapter: "codex"}}
	if err := s.RegisterRunner(ctx, "r", caps); err != nil {
		t.Fatal(err)
	}
	if err := s.HeartbeatRunner(ctx, "missing"); err != domain.ErrNotFound {
		t.Fatal(err)
	}
	runners, err := s.ListRunners(ctx)
	if err != nil || len(runners) != 1 || !runners[0].Online || len(runners[0].Harnesses) != 1 {
		t.Fatal(runners, err)
	}
	check := func(free int) {
		t.Helper()
		agents, err := s.ListAgents(ctx)
		if err != nil || len(agents) != 1 || agents[0].Free != free || agents[0].Occupied != 1-free || agents[0].OnlineRunners != 1 {
			t.Fatal(agents, err)
		}
	}
	agents, err := s.ListAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 0 {
		t.Fatal(agents)
	}
	agent := domain.Agent{Name: "a", Harness: "cli", GiteaUsername: "a", Enabled: true, MaxConcurrency: 1, Roles: []string{"executor"}, Tiers: []string{"medium"}, Effort: "high"}
	agent.GiteaUsername = " manual "
	agent.Model = "manual"
	if err := s.UpsertAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterRunner(ctx, "r", caps); err != nil {
		t.Fatal(err)
	}
	agents, err = s.ListAgents(ctx)
	if err != nil || len(agents) != 1 || agents[0].GiteaUsername != "manual" {
		t.Fatal(agents, err)
	}
	check(1)
	in := domain.ClaimInput{RunnerID: "r", Harnesses: []string{"cli"}}
	if v, e := s.ClaimDispatch(ctx, in); e != nil || v != nil {
		t.Fatal(v, e)
	}
	for range 2 {
		if _, e := s.Create(ctx, domain.CreateInput{Owner: "a", Repo: "b", Status: "queued", Title: "work", IssueNumbers: []int64{7}}); e != nil {
			t.Fatal(e)
		}
	}
	type result struct {
		item *domain.DispatchRun
		err  error
	}
	ch := make(chan result, 2)
	for range 2 {
		go func() { v, e := s.ClaimDispatch(ctx, in); ch <- result{v, e} }()
	}
	x, y := <-ch, <-ch
	if x.err != nil {
		x, y = y, x
	}
	v := x.item
	if x.err != nil || y.err != domain.ErrAgentBusy || v == nil || v.ID != 1 || v.Harness != "cli" || v.ModelName != "manual" || v.Effort != "high" || v.GiteaUsername != "manual" || v.AgentName != "a" || v.LeaseExpiresAt == nil || !slices.Equal(v.IssueNumbers, []int64{7}) {
		t.Fatal(v, x.err, y.err)
	}
	check(0)
	url := "https://example.org/a/b/pulls/3"
	n := int64(3)
	saved, e := s.Update(ctx, v.ID, domain.UpdateInput{PRURL: &url, PRNumber: &n})
	if e != nil || saved.PRURL != url || saved.PRNumber != n {
		t.Fatal(saved, e)
	}
	if e := s.HeartbeatDispatch(ctx, v.ID, "other", "", 300); e == nil {
		t.Fatal("wrong runner")
	}
	if e := s.HeartbeatDispatch(ctx, v.ID, "r", "review", 300); e != nil {
		t.Fatal(e)
	}
	after, e := s.Get(ctx, v.ID)
	if e != nil || after.Stage != "review" || !after.LeaseExpiresAt.After(*v.LeaseExpiresAt) {
		t.Fatal(after, e)
	}
	if e := db.Exec("UPDATE dispatch_runs SET lease_expires_at=? WHERE id=?", time.Now().UTC().Add(-time.Minute), v.ID).Error; e != nil {
		t.Fatal(e)
	}
	check(1)
	after, e = s.Get(ctx, v.ID)
	if e != nil || after.Status != "failed" || after.OutputMD == "" {
		t.Fatal(after, e)
	}
}

func TestTierRouting(t *testing.T) {
	for _, tc := range []struct {
		tier, wantTier, wantAgent string
		priority                  int
	}{
		{"hard", "hard", "b", 0},
		{"medium", "medium", "b", 10},
		{"", "medium", "a", 0},
	} {
		t.Run(tc.wantTier+"-"+tc.wantAgent, func(t *testing.T) {
			db, err := gorm.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer gorm.Close(db)
			ctx := t.Context()
			s := domain.NewService(infras.NewRepository(db))
			if err := s.UpsertAgent(ctx, domain.Agent{Name: "a", Harness: "a", Enabled: true, MaxConcurrency: 1, Roles: []string{"executor"}, Tiers: []string{"simple", "medium"}}); err != nil {
				t.Fatal(err)
			}
			if err := s.UpsertAgent(ctx, domain.Agent{Harness: "b", Name: "b", Enabled: true, Roles: []string{"executor"}, MaxConcurrency: 1, Tiers: []string{"medium", "hard", "medium"}, Priority: tc.priority}); err != nil {
				t.Fatal(err)
			}
			agents, err := s.ListAgents(ctx)
			if err != nil || len(agents) != 2 || len(agents[0].Tiers) != 2 || len(agents[1].Tiers) != 2 {
				t.Fatal(agents, err)
			}
			_, err = s.Create(ctx, domain.CreateInput{Owner: "alice", Repo: "demo", Title: "task", Status: "queued", Tier: tc.tier})
			if err != nil {
				t.Fatal(err)
			}
			claim := domain.ClaimInput{RunnerID: "r", Harnesses: []string{"a"}}
			if tc.tier == "hard" {
				if v, err := s.ClaimDispatch(ctx, claim); err != nil || v != nil {
					t.Fatal(v, err)
				}
			}
			claim.Harnesses = []string{"a", "b"}
			if tc.tier == "" {
				slices.Reverse(claim.Harnesses)
			}
			v, err := s.ClaimDispatch(ctx, claim)
			if err != nil || v == nil || v.AgentName != tc.wantAgent || v.Tier != tc.wantTier {
				t.Fatal(v, err)
			}
		})
	}
}

func TestQualityLoop(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	var active, calls, reviews atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"id":42,"full_name":"a/b"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/reviews") {
			reviews.Add(1)
			return
		}
		if active.Add(1) != 1 {
			t.Error("concurrent merges")
		}
		defer active.Add(-1)
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		if strings.HasSuffix(r.URL.Path, "/2/merge") {
			w.WriteHeader(409)
			return
		}
		w.Write([]byte(`{"sha":"abcdef"}`))
	}))
	defer srv.Close()
	client := gitea.NewClient(srv.URL, "", "token")
	settings := repo.NewService(configs.NewRepository(db), client)
	s.ConfigureQuality(settings, client)
	policy := repo.RepoConfig{Owner: "a", Repo: "b", AutoMerge: true, MaxReworkRounds: 1, MergeStyle: "rebase"}
	save := func() {
		if _, _, err := settings.SaveConfig(ctx, policy, gitea.AuthHeaders{}); err != nil {
			t.Fatal(err)
		}
	}
	save()
	create := func(role string, n int64, round int) *domain.DispatchRun {
		v, e := s.Create(ctx, domain.CreateInput{Owner: "a", Repo: "b", Title: "task", Role: role, AgentName: "a", PRNumber: n, PRURL: "link", Branch: "topic", Tier: "hard", IssueNumbers: []int64{7}, ReworkRound: round})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	check := func(v *domain.DispatchRun, e error, role, stage string, round int) {
		t.Helper()
		if e != nil || v.Status != "queued" || v.Role != role || v.Stage != stage || v.ReworkRound != round || v.PRNumber == 0 || v.PRURL != "link" || v.Branch != "topic" || v.Tier != "hard" || !slices.Equal(v.IssueNumbers, []int64{7}) {
			t.Fatal(v, e)
		}
	}
	v, e := s.ReportCI(ctx, create("executor", 1, 1).ID, domain.CIInput{State: "success"})
	check(v, e, "reviewer", "reviewing", 1)
	if v.ExcludeAgent != "a" {
		t.Fatal(v)
	}
	for _, round := range []int{0, 1} {
		for _, kind := range []string{"ci", "review", "conflict"} {
			stage := "reworking"
			switch kind {
			case "ci":
				v, e = s.ReportCI(ctx, create("executor", 1, round).ID, domain.CIInput{State: "failure", LogExcerpt: "details"})
			case "review":
				id := create("reviewer", 1, round).ID
				v, e = s.ReportReview(ctx, id, domain.ReviewInput{Verdict: "changes_requested", SummaryMD: "details", PostGiteaReview: true})
				saved, err := s.Get(ctx, id)
				if err != nil || saved.Status != "succeeded" || saved.OutputMD != "details" || saved.ReviewVerdict != "changes_requested" {
					t.Fatal(saved, err)
				}
			case "conflict":
				stage = "rebasing"
				v, e = s.ReportReview(ctx, create("reviewer", 2, round).ID, domain.ReviewInput{Verdict: "approved"})
			}
			if round == 1 {
				check(v, e, "arbiter", "escalated", 1)
			} else {
				check(v, e, "executor", stage, 1)
			}
			if kind != "conflict" && !strings.Contains(v.PromptMD, "details") {
				t.Fatal(v)
			}
		}
	}
	ids := []int64{create("reviewer", 3, 0).ID, create("reviewer", 4, 0).ID}
	done := make(chan bool, 2)
	for _, id := range ids {
		go func() {
			run, err := s.ReportReview(ctx, id, domain.ReviewInput{Verdict: "approved", PostGiteaReview: true})
			done <- err == nil && run.Stage == "merged" && run.MergeSHA == "abcdef" && run.Status == "succeeded"
		}()
	}
	for range ids {
		if !<-done {
			t.Error("merge failed")
		}
	}
	policy.AutoMerge = false
	save()
	v, e = s.ReportReview(ctx, create("reviewer", 5, 0).ID, domain.ReviewInput{Verdict: "approved"})
	if e != nil || v.Stage == "merged" || calls.Load() != 4 || reviews.Load() != 4 {
		t.Fatal(v, e, calls.Load(), reviews.Load())
	}
}

func TestAgentRouting(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	for i, name := range []string{"b", "a"} {
		if err := s.UpsertAgent(ctx, domain.Agent{Harness: name, Name: name, Enabled: true, Roles: []string{"reviewer"}, MaxConcurrency: 2, Priority: i, Tiers: []string{"medium"}}); err != nil {
			t.Fatal(err)
		}
	}
	claim := domain.ClaimInput{RunnerID: "r", Harnesses: []string{"a", "b"}}
	for _, tc := range []struct{ preferred, exclude, want string }{{"b", "", "b"}, {"", "a", "b"}, {"", "a", "a"}} {
		v, e := s.Create(ctx, domain.CreateInput{Owner: "a", Repo: "b", Title: "task", Status: "queued", Role: "reviewer", PreferredAgent: tc.preferred, ExcludeAgent: tc.exclude})
		if e != nil {
			t.Fatal(e)
		}
		if tc.preferred != "" {
			other, e := s.ClaimDispatch(ctx, domain.ClaimInput{RunnerID: "r", Harnesses: []string{"a"}})
			if e != nil || other != nil {
				t.Fatal(other, e)
			}
		}
		got, e := s.ClaimDispatch(ctx, claim)
		if e != nil || got == nil || got.ID != v.ID || got.AgentName != tc.want {
			t.Fatal(tc, got, e)
		}
	}
}

func TestSharedHarnessReview(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	if err := s.RegisterRunner(ctx, "runner", []domain.RunnerHarness{{Name: "cli", Adapter: "command", MaxConcurrency: 3}}); err != nil {
		t.Fatal(err)
	}
	repo := infras.NewRepository(db)
	if _, err := repo.UpsertAccountToken(ctx, " Bot ", "sample"); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"first", "second"} {
		a := domain.Agent{Name: name, GiteaUsername: "Bot", Harness: "cli", Enabled: true, Roles: []string{"reviewer"}, Tiers: []string{"hard"}, Priority: i, MaxConcurrency: 1, Model: "base", Effort: "low"}
		if err := s.UpsertAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	in := domain.CreateInput{Owner: "org", Repo: "demo", Title: "review", Status: "queued", Role: "reviewer", PreferredAgent: "first", Tier: "simple", ModelName: "override", Effort: "high"}
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.Tier = ""
	run, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ClaimDispatch(ctx, domain.ClaimInput{RunnerID: "runner", Harnesses: []string{"cli"}})
	if err != nil || got == nil || got.ID != run.ID || got.AgentName != "first" || got.ModelName != "override" || got.Effort != "high" {
		t.Fatal(got, err)
	}
	if got.GiteaToken != "sample" {
		t.Fatal("missing claim credential")
	}
	single, err := s.Get(ctx, got.ID)
	if err != nil || single.GiteaToken != "" {
		t.Fatal("unexpected get result", err)
	}
	rows, err := s.List(ctx, domain.ListFilter{Owner: in.Owner, Repo: in.Repo})
	if err != nil || len(rows) == 0 {
		t.Fatal("missing dispatch", err)
	}
	for _, row := range rows {
		if row.GiteaToken != "" {
			t.Fatal("credential in list")
		}
	}
	h, err := s.ListHarnesses(ctx)
	if err != nil || len(h) != 1 || h[0].Occupied != 1 || h[0].Free != 2 {
		t.Fatal(h, err)
	}
}

func TestListAfterTransfer(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	s := domain.NewService(infras.NewRepository(db))
	for _, id := range []int64{42, 43} {
		_, err := s.Create(t.Context(), domain.CreateInput{RepoID: id, Owner: "org", Repo: "old-name", Title: "test"})
		if err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.List(t.Context(), domain.ListFilter{RepoID: 42, Owner: "other", Repo: "new-name"})
	if err != nil || len(items) != 1 || items[0].RepoID != 42 {
		t.Fatal(items, err)
	}
}

func TestPauseAndCancel(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	if err := s.UpsertAgent(ctx, domain.Agent{Name: "a", Harness: "cli", Enabled: true, MaxConcurrency: 1, Roles: []string{"executor"}, Tiers: []string{"medium"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO repo_configs(repo_id,owner,repo,paused) VALUES(1,'a','b',1)").Error; err != nil {
		t.Fatal(err)
	}
	claim := domain.ClaimInput{RunnerID: "r", Harnesses: []string{"cli"}}
	for _, id := range []int64{0, 1} {
		if _, err := s.Create(ctx, domain.CreateInput{RepoID: id, Owner: "a", Repo: "b", Title: "work", Status: "queued"}); err != nil {
			t.Fatal(err)
		}
	}
	if v, err := s.ClaimDispatch(ctx, claim); v != nil || err != nil {
		t.Fatal(v, err)
	}
	if _, err := s.CancelDispatch(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE repo_configs SET paused=0").Error; err != nil {
		t.Fatal(err)
	}
	v, err := s.ClaimDispatch(ctx, claim)
	if err != nil || v == nil || v.ID != 2 {
		t.Fatal(v, err)
	}
	v, err = s.CancelDispatch(ctx, v.ID)
	if err != nil || v.Status != "cancelled" || v.Stage != "cancelled" || v.LeaseExpiresAt != nil || v.FinishedAt == nil {
		t.Fatal(v, err)
	}
	if err := s.HeartbeatDispatch(ctx, v.ID, "r", "running", 120); err != domain.ErrSlotBusy {
		t.Fatal(err)
	}
	failed := "failed"
	if _, err := s.Update(ctx, v.ID, domain.UpdateInput{Status: &failed}); err == nil {
		t.Fatal("late update accepted")
	}
}

func TestAutomation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		required  bool
		ci, stage string
	}{
		{"pending", true, `{"total_count":1,"state":"pending"}`, "pr_open"},
		{"missing", true, `{}`, "pr_open"},
		{"optional", false, `{}`, "reviewing"},
		{"optional pending", false, `{"total_count":1,"state":"pending"}`, "pr_open"},
		{"failure", true, `{"total_count":1,"state":"failure","statuses":[{"state":"failure","context":"lint","description":"bad"}]}`, "reworking"},
		{"success", true, `{"total_count":1,"state":"success","statuses":[{"state":"success","context":"lint","description":"passed"}]}`, "reviewing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db, err := gorm.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer gorm.Close(db)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("unexpected merge")
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/issues"):
					w.Write([]byte(`[{"state":"open","title":"task","number":1,"labels":[{"name":"status/ready"},{"name":"tier/hard"}]},{"state":"open","title":"existing","number":2,"labels":[{"name":"status/ready"}]}]`))
				case strings.HasSuffix(r.URL.Path, "/pulls/3"):
					w.Write([]byte(`{"state":"open","head":{"sha":"abc"}}`))
				case strings.HasSuffix(r.URL.Path, "/commits/abc/status"):
					w.Write([]byte(tc.ci))
				default:
					w.Write([]byte(`{"id":42,"full_name":"a/b"}`))
				}
			}))
			defer srv.Close()
			client := gitea.NewClient(srv.URL, "", "token")
			store := configs.NewRepository(db)
			s := domain.NewService(infras.NewRepository(db))
			s.ConfigureQuality(repo.NewService(store, client), client)
			cfg := repo.RepoConfig{RepoID: 42, Owner: "a", Repo: "b", Enabled: true, EnableDispatches: true, Paused: true, AutoMerge: true, MaxReworkRounds: 2, MergeStyle: "squash", RequireCI: tc.required}
			save := func() {
				if _, e := store.Save(ctx, cfg); e != nil {
					t.Fatal(e)
				}
			}
			tick := func(count int) []domain.DispatchRun {
				if e := s.AutoTick(ctx); e != nil {
					t.Fatal(e)
				}
				runs, e := s.List(ctx, domain.ListFilter{RepoID: 42, Owner: "a", Repo: "b"})
				if e != nil || len(runs) != count {
					t.Fatal(e, runs)
				}
				return runs
			}
			save()
			tick(0)
			cfg.Paused = false
			save()
			_, err = s.Create(ctx, domain.CreateInput{RepoID: 42, Owner: "a", Repo: "b", Role: "executor", AgentName: "worker", Title: "existing", Stage: "pr_open", Status: domain.StatusSucceeded, PRNumber: 3, Branch: "topic", IssueNumbers: []int64{2}})
			if err != nil {
				t.Fatal(err)
			}
			count := 3
			if tc.stage == "pr_open" {
				count = 2
			}
			tick(count)
			runs := tick(count)
			queued := runs[count-2]
			if queued.Stage != "queued" || queued.Tier != "hard" || queued.IssueNumbers[0] != 1 {
				t.Fatal(queued)
			}
			next := runs[0]
			if count == 2 {
				next = runs[1]
			}
			if next.Stage != tc.stage {
				t.Fatal(next)
			}
			if tc.name == "failure" && (next.Role != "executor" || next.Branch != "topic" || !strings.Contains(next.PromptMD, "bad")) {
				t.Fatal(next)
			}
			if tc.name == "success" {
				if next.Role != "reviewer" || next.ExcludeAgent != "worker" || !strings.Contains(next.PromptMD, "lint (success): passed") {
					t.Fatal(next)
				}
				cfg.Paused = true
				save()
				if _, e := s.ReportReview(ctx, next.ID, domain.ReviewInput{Verdict: "approved"}); e != nil {
					t.Fatal(e)
				}
			}
		})
	}
}
