package domain_test

import (
	"context"
	"gitea-ext/module/ruling/domain"
	"gitea-ext/module/ruling/infras"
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
	in := domain.CreateInput{Owner: "Alice", Repo: "Demo", Title: "test", IssueNumbers: []int64{4, 2, 4, 0, -1}, Category: domain.CategoryNeedsUser, BodyMD: "original"}
	v, err := s.Create(ctx, in)
	if err != nil || v.Owner != "alice" || v.Repo != "demo" || !slices.Equal(v.IssueNumbers, []int64{2, 4}) {
		t.Fatal(v, err)
	}
	other, err := s.Create(ctx, domain.CreateInput{Owner: "alice", Repo: "demo", Title: "second", IssueNumbers: []int64{4}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Code != "R1" || v.Status != "pending" || v.ResolvedAt != nil || other.Code != "R2" || other.ResolvedAt == nil {
		t.Fatal(v, other)
	}
	independent, err := s.Create(ctx, domain.CreateInput{Owner: "alice", Repo: "demo2", Title: "third"})
	if err != nil || independent.Code != "R1" {
		t.Fatal(independent, err)
	}
	calls := 0
	s.SetOnDecided(func(_ context.Context, r domain.Ruling) {
		calls++
		if r.Status != "resolved" || !slices.Equal(r.IssueNumbers, []int64{2, 4}) {
			t.Fatal(r)
		}
	})
	d := domain.DecideInput{DecisionMD: "yes", OverrideTier: "hard", OverrideAgent: "a"}
	v, err = s.Decide(ctx, v.ID, d)
	if err != nil || v.OverrideTier != "hard" || v.OverrideAgent != "a" || v.UserDecisionMD != "yes" || v.Category != "adopted" || v.ResolvedAt == nil || v.Status != "resolved" || v.BodyMD != "original" {
		t.Fatal(v, err)
	}
	if _, err = s.Decide(ctx, v.ID, d); err != domain.ErrConflict {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	for _, body := range []string{"one", "two"} {
		if _, err = s.AddAmendment(ctx, v.ID, domain.AmendmentInput{BodyMD: body}); err != nil {
			t.Fatal(err)
		}
	}
	v, err = s.Get(ctx, v.ID)
	if err != nil || v.BodyMD != "original" || len(v.Amendments) != 2 || v.Amendments[0].BodyMD != "one" || v.Amendments[1].BodyMD != "two" {
		t.Fatal(v, err)
	}
	for _, filter := range []domain.ListFilter{{IssueNumber: 2}, {Category: "adopted"}} {
		filter.Owner, filter.Repo = "alice", "demo"
		items, err := s.List(ctx, filter)
		if err != nil || len(items) != 1 || items[0].ID != v.ID || !slices.Equal(items[0].IssueNumbers, []int64{2, 4}) || items[0].AmendmentCount != 2 {
			t.Fatal(items, err)
		}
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
