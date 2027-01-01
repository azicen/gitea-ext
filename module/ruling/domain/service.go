package domain

import (
	"context"
	"gitea-ext/pkg/server"
	"slices"
	"strings"
	"time"
)

type Service struct {
	repo      Repository
	onDecided func(context.Context, Ruling)
}

func (s *Service) SetOnDecided(fn func(context.Context, Ruling)) { s.onDecided = fn }

func NewService(repo Repository) *Service { return &Service{repo: repo} }
func normalize(v string) string           { return strings.ToLower(strings.TrimSpace(v)) }
func validCategory(v string) bool {
	return v == CategoryAutoRuled || v == CategoryNeedsUser || v == CategoryAdopted
}
func (in *CreateInput) Validate() error {
	in.Owner, in.Repo = normalize(in.Owner), normalize(in.Repo)
	in.Title = strings.TrimSpace(in.Title)
	if in.Category == "" {
		in.Category = CategoryAutoRuled
	}
	if in.RepoID < 0 || !server.ValidRepoSegment(in.Owner) || !server.ValidRepoSegment(in.Repo) || in.Title == "" || !validOverride(in.OverrideTier) || !validCategory(in.Category) {
		return ErrInvalid
	}
	return nil
}
func (s *Service) Create(ctx context.Context, in CreateInput) (*Ruling, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	issues := []int64{}
	for _, n := range in.IssueNumbers {
		if n > 0 {
			issues = append(issues, n)
		}
	}
	slices.Sort(issues)
	now := time.Now().UTC()
	item := &Ruling{OverrideTier: in.OverrideTier, OverrideAgent: in.OverrideAgent, RepoID: in.RepoID, Owner: in.Owner, Repo: in.Repo, Title: in.Title, Category: in.Category, Arbiter: in.Arbiter, BodyMD: in.BodyMD, IssueNumbers: slices.Compact(issues), CreatedAt: now}
	item.Amendments = []Amendment{}
	if item.Category == CategoryNeedsUser {
		item.Status = StatusPending
	} else {
		item.Status = StatusResolved
		item.ResolvedAt = &now
	}
	if err := s.repo.Create(ctx, item); err != nil {
		return nil, err
	}
	return item, nil
}
func (f *ListFilter) Validate() error {
	f.Owner, f.Repo = normalize(f.Owner), normalize(f.Repo)
	if f.RepoID < 0 || f.RepoID == 0 && (!server.ValidRepoSegment(f.Owner) || !server.ValidRepoSegment(f.Repo)) || f.IssueNumber < 0 || (f.Category != "" && !validCategory(f.Category)) || (f.Status != "" && f.Status != StatusPending && f.Status != StatusResolved) {
		return ErrInvalid
	}
	return nil
}
func (s *Service) List(ctx context.Context, f ListFilter) ([]Ruling, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, f)
}
func (s *Service) Get(ctx context.Context, id int64) (*Ruling, error) { return s.repo.Get(ctx, id) }
func (s *Service) AddAmendment(ctx context.Context, id int64, in AmendmentInput) (*Amendment, error) {
	if strings.TrimSpace(in.BodyMD) == "" {
		return nil, ErrInvalid
	}
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	a := &Amendment{RulingID: id, Author: in.Author, BodyMD: in.BodyMD, CreatedAt: time.Now().UTC()}
	if err := s.repo.AddAmendment(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}
func (s *Service) Decide(ctx context.Context, id int64, in DecideInput) (*Ruling, error) {
	if in.Category == "" {
		in.Category = CategoryAdopted
	}
	if !validOverride(in.OverrideTier) || !validCategory(in.Category) || strings.TrimSpace(in.DecisionMD) == "" {
		return nil, ErrInvalid
	}
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	if err := s.repo.Decide(ctx, id, in, time.Now().UTC()); err != nil {
		return nil, err
	}
	item, err := s.Get(ctx, id)
	if err == nil && s.onDecided != nil {
		s.onDecided(ctx, *item)
	}
	return item, err
}

func validOverride(v string) bool { return v == "" || v == "simple" || v == "medium" || v == "hard" }
