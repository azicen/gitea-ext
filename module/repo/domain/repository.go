package domain

import (
	"context"
	"gitea-ext/pkg/gitea"
)

type ConfigRepository interface {
	Get(context.Context, string, string) (*RepoConfig, bool, error)
	Upsert(context.Context, RepoConfig) (RepoConfig, error)
	List(context.Context) ([]RepoConfig, error)
	ListEnabled(context.Context) ([]RepoConfig, error)
}

type GiteaGateway interface {
	EditIssueState(ctx context.Context, owner, repo string, index int64, state string, auth gitea.AuthHeaders) (gitea.Issue, error)
	ListIssues(ctx context.Context, owner, repo string, auth gitea.AuthHeaders) ([]gitea.Issue, error)
	ListDependenciesBatch(ctx context.Context, owner, repo string, indices []int64, auth gitea.AuthHeaders) (map[int64][]gitea.Issue, error)
	AllProjectAssignments(ctx context.Context, owner, repo string, auth gitea.AuthHeaders) (gitea.ProjectAssignments, error)
	AddIssueLabels(ctx context.Context, owner, repo string, index int64, labelIDs []int64, auth gitea.AuthHeaders) ([]gitea.Label, error)
	ListLabels(ctx context.Context, owner, repo string, auth gitea.AuthHeaders) ([]gitea.Label, error)
	CreateLabel(ctx context.Context, owner, repo string, opt gitea.CreateLabelOption, auth gitea.AuthHeaders) (gitea.Label, error)
	EditLabel(ctx context.Context, owner, repo string, id int64, opt gitea.CreateLabelOption, auth gitea.AuthHeaders) (gitea.Label, error)
	ListAccessibleRepos(context.Context, gitea.AuthHeaders) ([]gitea.RepoRef, error)
	HasStaticToken() bool
}
