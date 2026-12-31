package domain

import (
	"context"
	"errors"
	"fmt"
	"gitea-ext/pkg/gitea"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
)

type topicEntry struct {
	enabled bool
	expires time.Time
}

type repoReconcile struct {
	gate        chan struct{}
	lastSuccess time.Time
}

type Service struct {
	repo         ConfigRepository
	client       GiteaGateway
	ttl          time.Duration
	managedTopic string
	mu           sync.RWMutex
	topics       map[string]topicEntry
	reconciles   map[string]*repoReconcile
}

func NewService(repo ConfigRepository, gw GiteaGateway, ttl time.Duration, managedTopic string) *Service {
	return &Service{repo: repo, client: gw, ttl: ttl, managedTopic: strings.ToLower(strings.TrimSpace(managedTopic)), topics: map[string]topicEntry{}, reconciles: map[string]*repoReconcile{}}
}

func key(o, n string) string { return strings.ToLower(o + "/" + n) }
func (s *Service) InvalidateRepo(o, n string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.topics, key(o, n))
}

func (s *Service) TriggerReconcileAsync(o, n string) {
	if !s.client.HasStaticToken() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, e := s.ReconcileRepoLabels(ctx, o, n, false, gitea.AuthHeaders{}); e != nil {
			log.Printf("webhook reconciliation: %v", e)
		}
	}()
}

func (s *Service) status(o, n string, c *RepoConfig, enabled bool) RepoStatus {
	source := "topic"
	if c != nil {
		source = "db"
	} else {
		if s.managedTopic == "" {
			source = "default"
			enabled = true
		}
		c = &RepoConfig{Owner: o, Repo: n, Enabled: enabled, EnableDAG: enabled, EnableLabelGuard: enabled, EnableRulings: enabled, EnableDispatches: enabled}
	}
	return RepoStatus{Owner: o, Repo: n, Enabled: c.Enabled, Config: *c, Source: source, Topic: s.managedTopic}
}

func (s *Service) GetRepoStatus(ctx context.Context, o, n string, refresh bool, a gitea.AuthHeaders) (RepoStatus, error) {
	c, ok, e := s.repo.Get(ctx, o, n)
	if e != nil {
		return RepoStatus{}, e
	}
	if ok {
		return s.status(o, n, c, false), nil
	}
	enabled, e := s.topicEnabled(ctx, o, n, refresh, a)
	return s.status(o, n, nil, enabled), e
}

func (s *Service) IsRepoEnabled(ctx context.Context, o, n string, refresh bool, a gitea.AuthHeaders) (bool, error) {
	st, e := s.GetRepoStatus(ctx, o, n, refresh, a)
	return st.Enabled, e
}

func (s *Service) ManagedTopic() string { return s.managedTopic }

func (s *Service) topicEnabled(ctx context.Context, owner, repo string, refresh bool, auth gitea.AuthHeaders) (bool, error) {
	if s.managedTopic == "" {
		return true, nil
	}
	key := strings.ToLower(owner + "/" + repo)
	cache := s.client.HasStaticToken() && s.ttl > 0
	if cache && !refresh {
		s.mu.RLock()
		entry := s.topics[key]
		s.mu.RUnlock()
		if time.Now().Before(entry.expires) {
			return entry.enabled, nil
		}
	}
	topics, err := s.client.ListRepoTopics(ctx, owner, repo, auth)
	if err != nil {
		return false, err
	}
	enabled := false
	for _, topic := range topics {
		if strings.EqualFold(topic, s.managedTopic) {
			enabled = true
			break
		}
	}
	if cache {
		s.mu.Lock()
		s.topics[key] = topicEntry{enabled, time.Now().Add(s.ttl)}
		s.mu.Unlock()
	}
	return enabled, nil
}

func normalizeColor(color string) string { return strings.ToLower(strings.TrimPrefix(color, "#")) }

func (s *Service) ReconcileRepoLabels(ctx context.Context, owner, repo string, force bool, auth gitea.AuthHeaders) (ReconcileResult, error) {
	st, err := s.GetRepoStatus(ctx, owner, repo, force, auth)
	if err != nil {
		return ReconcileResult{}, err
	}
	return s.ReconcileStatus(ctx, st, force, auth)
}

func (s *Service) ReconcileStatus(ctx context.Context, st RepoStatus, force bool, auth gitea.AuthHeaders) (ReconcileResult, error) {
	owner, repo := st.Owner, st.Repo
	result := ReconcileResult{Enabled: st.Enabled}
	if !st.Enabled || !st.Config.EnableLabelGuard {
		return result, nil
	}
	key := strings.ToLower(owner + "/" + repo)
	s.mu.Lock()
	state := s.reconciles[key]
	if state == nil {
		state = &repoReconcile{gate: make(chan struct{}, 1)}
		s.reconciles[key] = state
	}
	s.mu.Unlock()
	select {
	case state.gate <- struct{}{}:
		defer func() { <-state.gate }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	if !force && time.Since(state.lastSuccess) < time.Minute {
		result.Skipped = true
		return result, nil
	}
	labels, err := s.client.ListLabels(ctx, owner, repo, auth)
	if err != nil {
		return result, err
	}
	byName := make(map[string]gitea.Label, len(labels))
	for _, label := range labels {
		byName[strings.ToLower(label.Name)] = label
	}
	for _, want := range DefaultManagedLabels() {
		label, ok := byName[want.Name]
		if !ok {
			if _, err := s.client.CreateLabel(ctx, owner, repo, want, auth); err != nil {
				return result, err
			}
			result.Created++
		} else if !label.Exclusive || label.IsArchived || label.Name != want.Name || normalizeColor(label.Color) != normalizeColor(want.Color) || label.Description != want.Description {
			if _, err := s.client.EditLabel(ctx, owner, repo, label.ID, want, auth); err != nil {
				return result, err
			}
			result.Updated++
		}
	}
	state.lastSuccess = time.Now()
	return result, nil
}

func (s *Service) ReconcileAllManagedRepos(ctx context.Context) (created, updated int, err error) {

	if !s.client.HasStaticToken() {
		return 0, 0, nil
	}
	auth := gitea.AuthHeaders{}
	repos := map[string]gitea.RepoRef{}
	var failures []error
	rows, e := s.repo.ListEnabled(ctx)
	if e != nil {
		failures = append(failures, e)
	}
	for _, c := range rows {
		if c.EnableLabelGuard {
			repos[key(c.Owner, c.Repo)] = gitea.RepoRef{Owner: c.Owner, Name: c.Repo}
		}
	}
	if s.managedTopic != "" {
		refs, e := s.client.SearchReposByTopic(ctx, s.managedTopic, auth)
		if e != nil {
			failures = append(failures, e)
		}
		for _, r := range refs {
			repos[key(r.Owner, r.Name)] = r
		}
	}
	for _, r := range repos {
		if ctx.Err() != nil {
			failures = append(failures, ctx.Err())
			break
		}
		result, e := s.ReconcileRepoLabels(ctx, r.Owner, r.Name, true, auth)
		created += result.Created
		updated += result.Updated
		if e != nil {
			failures = append(failures, fmt.Errorf("%s/%s: %w", r.Owner, r.Name, e))
		}
	}
	return created, updated, errors.Join(failures...)
}

func item(st RepoStatus) ManagedRepoItem {
	return ManagedRepoItem{Owner: st.Owner, Repo: st.Repo, FullName: st.Owner + "/" + st.Repo, Enabled: st.Enabled, Source: st.Source, Config: st.Config}
}

func (s *Service) ListManagedRepos(ctx context.Context, a gitea.AuthHeaders) ([]ManagedRepoItem, error) {
	refs, e := s.client.ListAccessibleRepos(ctx, a)
	if e != nil {
		return nil, e
	}
	rows, e := s.repo.List(ctx)
	if e != nil {
		return nil, e
	}
	items := make([]ManagedRepoItem, 0, len(rows))
	seen := map[string]bool{}
	for _, c := range rows {
		seen[key(c.Owner, c.Repo)] = true
		items = append(items, item(s.status(c.Owner, c.Repo, &c, false)))
	}
	var topics map[string]bool
	for _, r := range refs {
		k := key(r.Owner, r.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		if topics == nil && s.managedTopic != "" {
			matches, e := s.client.SearchReposByTopic(ctx, s.managedTopic, a)
			if e != nil {
				return nil, e
			}
			topics = map[string]bool{}
			for _, m := range matches {
				topics[key(m.Owner, m.Name)] = true
			}
		}
		items = append(items, item(s.status(r.Owner, r.Name, nil, topics[k])))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].FullName < items[j].FullName })
	return items, nil
}

func (s *Service) SaveConfig(ctx context.Context, c RepoConfig, a gitea.AuthHeaders) (ManagedRepoItem, ReconcileResult, error) {
	for _, p := range []*string{&c.Owner, &c.Repo} {
		*p = strings.ToLower(strings.TrimSpace(*p))
		if *p == "" || *p == "." || *p == ".." || strings.ContainsAny(*p, `/\`) {
			return ManagedRepoItem{}, ReconcileResult{}, errors.New("invalid repository")
		}
	}
	saved, e := s.repo.Upsert(ctx, c)
	if e != nil {
		return ManagedRepoItem{}, ReconcileResult{}, e
	}
	s.InvalidateRepo(saved.Owner, saved.Repo)
	res := ReconcileResult{Enabled: saved.Enabled}
	if saved.Enabled && saved.EnableLabelGuard && s.client.HasStaticToken() {
		res, e = s.ReconcileRepoLabels(ctx, saved.Owner, saved.Repo, true, a)
	}
	// A populated item indicates a committed save even when reconciliation failed.
	return item(s.status(saved.Owner, saved.Repo, &saved, false)), res, e
}
