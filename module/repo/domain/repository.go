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
	ListRepoTopics(ctx context.Context, owner, repo string, auth gitea.AuthHeaders) ([]string, error)
	SearchReposByTopic(ctx context.Context, topic string, auth gitea.AuthHeaders) ([]gitea.RepoRef, error)
	ListLabels(ctx context.Context, owner, repo string, auth gitea.AuthHeaders) ([]gitea.Label, error)
	CreateLabel(ctx context.Context, owner, repo string, opt gitea.CreateLabelOption, auth gitea.AuthHeaders) (gitea.Label, error)
	EditLabel(ctx context.Context, owner, repo string, id int64, opt gitea.CreateLabelOption, auth gitea.AuthHeaders) (gitea.Label, error)
	ListAccessibleRepos(context.Context, gitea.AuthHeaders) ([]gitea.RepoRef, error)
	HasStaticToken() bool
}
