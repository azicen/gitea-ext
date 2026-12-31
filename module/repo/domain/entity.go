package domain

import (
	"gitea-ext/pkg/gitea"
	"time"
)

type RepoConfig struct {
	Owner            string    `json:"owner"`
	Repo             string    `json:"repo"`
	Enabled          bool      `json:"enabled"`
	EnableDAG        bool      `json:"enable_dag"`
	EnableRulings    bool      `json:"enable_rulings"`
	EnableDispatches bool      `json:"enable_dispatches"`
	EnableLabelGuard bool      `json:"enable_label_guard"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type RepoStatus struct {
	Owner   string     `json:"owner"`
	Repo    string     `json:"repo"`
	Enabled bool       `json:"enabled"`
	Source  string     `json:"source"`
	Config  RepoConfig `json:"config"`
	Topic   string     `json:"topic"`
}

type ManagedRepoItem struct {
	Owner    string     `json:"owner"`
	Repo     string     `json:"repo"`
	Enabled  bool       `json:"enabled"`
	Source   string     `json:"source"`
	Config   RepoConfig `json:"config"`
	FullName string     `json:"full_name"`
}

type ReconcileResult struct {
	Enabled bool `json:"enabled"`
	Skipped bool `json:"skipped"`
	Created int  `json:"created"`
	Updated int  `json:"updated"`
}

func DefaultManagedLabels() []gitea.CreateLabelOption {
	return []gitea.CreateLabelOption{
		{Name: "status/doing", Color: "#0969da", Description: "任务进行中（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "status/blocked", Color: "#cf222e", Description: "任务已阻塞（由 gitea-ext 自动维护）", Exclusive: true},
	}
}
