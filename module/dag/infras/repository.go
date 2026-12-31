package infras

import (
	"context"
	"gitea-ext/pkg/gitea"
)

type Repository struct{ *gitea.Client }

func (s Repository) LoadGraph(ctx context.Context, owner, repo string, auth gitea.AuthHeaders) ([]gitea.Issue, map[int64][]gitea.Issue, gitea.ProjectAssignments, error) {
	issues, err := s.ListIssues(ctx, owner, repo, auth)
	if err != nil {
		return nil, nil, gitea.ProjectAssignments{}, err
	}

	indices := make([]int64, 0, len(issues))
	for _, it := range issues {
		indices = append(indices, it.Number)
	}
	depsMap, err := s.ListDependenciesBatch(ctx, owner, repo, indices, auth)
	if err != nil {
		return nil, nil, gitea.ProjectAssignments{}, err
	}

	a, err := s.AllProjectAssignments(ctx, owner, repo, auth)
	if err != nil {
		return nil, nil, gitea.ProjectAssignments{}, err
	}
	return issues, depsMap, a, nil
}
