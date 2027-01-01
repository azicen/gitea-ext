package domain_test

import (
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/module/dispatch/infras"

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

func TestSlotClaims(t *testing.T) {
	db, err := gorm.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer gorm.Close(db)
	ctx := t.Context()
	s := domain.NewService(infras.NewRepository(db))
	caps := []domain.RunnerCapability{{Agent: "a", DefaultModel: "m", DefaultEffort: "high"}}
	if err := s.RegisterRunner(ctx, "r", caps); err != nil {
		t.Fatal(err)
	}
	if err := s.HeartbeatRunner(ctx, "missing"); err != domain.ErrNotFound {
		t.Fatal(err)
	}
	runners, err := s.ListRunners(ctx)
	if err != nil || len(runners) != 1 || !runners[0].Online || len(runners[0].Capabilities) != 1 {
		t.Fatal(runners, err)
	}
	check := func(free int) {
		t.Helper()
		slots, err := s.ListSlots(ctx)
		if err != nil || len(slots) != 1 || slots[0].Free != free || slots[0].Occupied != 1-free || slots[0].OnlineRunners != 1 {
			t.Fatal(slots, err)
		}
	}
	check(1)
	slots, err := s.ListSlots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	slot := slots[0]
	if slot.GiteaUsername != "a" {
		t.Fatal(slot)
	}
	slot.GiteaUsername = " manual "
	slot.DefaultModel = "manual"
	if err := s.UpsertSlot(ctx, slot); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterRunner(ctx, "r", caps); err != nil {
		t.Fatal(err)
	}
	slots, err = s.ListSlots(ctx)
	if err != nil || len(slots) != 1 || slots[0].GiteaUsername != "manual" {
		t.Fatal(slots, err)
	}
	in := domain.ClaimInput{RunnerID: "r", Agents: []string{"a"}}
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
	if x.err != nil || y.err != domain.ErrSlotBusy || v == nil || v.ID != 1 || v.ModelName != "manual" || v.Effort != "high" || v.AgentName != "a" || v.LeaseExpiresAt == nil || !slices.Equal(v.IssueNumbers, []int64{7}) {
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
			if err := s.RegisterRunner(ctx, "r", []domain.RunnerCapability{{Agent: "a", Tiers: []string{"simple", "medium"}}}); err != nil {
				t.Fatal(err)
			}
			if err := s.UpsertSlot(ctx, domain.AgentSlot{Name: "b", Enabled: true, Roles: []string{"executor"}, MaxConcurrency: 1, Tiers: []string{"medium", "hard", "medium"}, Priority: tc.priority}); err != nil {
				t.Fatal(err)
			}
			slots, err := s.ListSlots(ctx)
			if err != nil || len(slots) != 2 || len(slots[0].Tiers) != 2 || len(slots[1].Tiers) != 2 {
				t.Fatal(slots, err)
			}
			_, err = s.Create(ctx, domain.CreateInput{Owner: "alice", Repo: "demo", Title: "task", Status: "queued", Tier: tc.tier})
			if err != nil {
				t.Fatal(err)
			}
			claim := domain.ClaimInput{RunnerID: "r", Agents: []string{"a"}}
			if tc.tier == "hard" {
				if v, err := s.ClaimDispatch(ctx, claim); err != nil || v != nil {
					t.Fatal(v, err)
				}
			}
			claim.Agents = []string{"a", "b"}
			if tc.tier == "" {
				slices.Reverse(claim.Agents)
			}
			v, err := s.ClaimDispatch(ctx, claim)
			if err != nil || v == nil || v.AgentName != tc.wantAgent || v.Tier != tc.wantTier {
				t.Fatal(v, err)
			}
		})
	}
}
