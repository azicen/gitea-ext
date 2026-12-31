package domain_test

import (
	"gitea-ext/module/dispatch/domain"
	"gitea-ext/module/dispatch/infras"
	"gitea-ext/pkg/gorm"
	"slices"
	"testing"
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
