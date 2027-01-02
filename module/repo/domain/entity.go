package domain

import (
	"gitea-ext/pkg/gitea"
	"time"
)

type RepoConfig struct {
	RepoID           int64     `json:"repo_id"`
	RequireCI        bool      `json:"require_ci"`
	AutoMerge        bool      `json:"auto_merge"`
	MaxReworkRounds  int       `json:"max_rework_rounds"`
	MergeStyle       string    `json:"merge_style"`
	Owner            string    `json:"owner"`
	Repo             string    `json:"repo"`
	Paused           bool      `json:"paused"`
	Enabled          bool      `json:"enabled"`
	EnableDAG        bool      `json:"enable_dag"`
	EnableRulings    bool      `json:"enable_rulings"`
	EnableDispatches bool      `json:"enable_dispatches"`
	EnableLabelGuard bool      `json:"enable_label_guard"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type RepoStatus struct {
	RepoID  int64      `json:"repo_id"`
	Owner   string     `json:"owner"`
	Repo    string     `json:"repo"`
	Enabled bool       `json:"enabled"`
	Config  RepoConfig `json:"config"`
}

type ManagedRepoItem struct {
	RepoID   int64      `json:"repo_id"`
	Owner    string     `json:"owner"`
	Repo     string     `json:"repo"`
	Enabled  bool       `json:"enabled"`
	Config   RepoConfig `json:"config"`
	FullName string     `json:"full_name"`
}

type ReconcileResult struct {
	Enabled bool `json:"enabled"`
	Skipped bool `json:"skipped"`
	Created int  `json:"created"`
	Synced  int  `json:"synced"`
	Updated int  `json:"updated"`
}

func DefaultManagedLabels() []gitea.CreateLabelOption {
	return []gitea.CreateLabelOption{
		{Name: "status/done", Color: "#1a7f37", Description: "任务已完成（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "status/doing", Color: "#0969da", Description: "任务进行中（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "status/ready", Color: "#0d9488", Description: "前置已完成，可立即执行（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "status/blocked", Color: "#cf222e", Description: "任务已阻塞（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "status/todo", Color: "#6e7781", Description: "等待前置任务完成（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "tier/simple", Color: "#2da44e", Description: "任务难度：简单（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "tier/medium", Color: "#0969da", Description: "任务难度：中等（由 gitea-ext 自动维护）", Exclusive: true},
		{Name: "tier/hard", Color: "#8250df", Description: "任务难度：困难（由 gitea-ext 自动维护）", Exclusive: true},
	}
}
