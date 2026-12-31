package dag

import (
	"context"
	"errors"
	"fmt"
	"gitea-ext/internal/gitea"
	"strings"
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
type ReconcileResult struct {
	Enabled, Skipped bool
	Created, Updated int
}

func DefaultManagedLabels() []gitea.CreateLabelOption {
	return []gitea.CreateLabelOption{
		{Name: "status/doing", Color: "#0969da", Description: "任务进行中（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "status/blocked", Color: "#cf222e", Description: "任务已阻塞（由 gitea-ext 自动维护）", Exclusive: true},
	}
}

// WithManagedTopic configures the service before it starts handling requests.
func (s *Service) WithManagedTopic(topic string) *Service {
	s.managedTopic = strings.ToLower(strings.TrimSpace(topic))
	return s
}
func (s *Service) ManagedTopic() string { return s.managedTopic }

func (s *Service) IsRepoEnabled(ctx context.Context, owner, repo string, refresh bool, auth gitea.AuthHeaders) (bool, error) {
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
	enabled, err := s.IsRepoEnabled(ctx, owner, repo, force, auth)
	result := ReconcileResult{Enabled: enabled}
	if err != nil || !enabled {
		return result, err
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
	if !s.client.HasStaticToken() || s.managedTopic == "" {
		return 0, 0, nil
	}
	auth := gitea.AuthHeaders{}
	repos, err := s.client.SearchReposByTopic(ctx, s.managedTopic, auth)
	if err != nil {
		return 0, 0, err
	}
	var failures []error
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
