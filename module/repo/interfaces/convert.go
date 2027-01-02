package interfaces

import (
	"gitea-ext/module/repo/domain"
)

type settings struct {
	RepoID          int64  `json:"repo_id"`
	RequireCI       bool   `json:"require_ci"`
	AutoMerge       bool   `json:"auto_merge"`
	MaxReworkRounds int    `json:"max_rework_rounds"`
	MergeStyle      string `json:"merge_style"`

	Paused     bool `json:"paused"`
	Enabled    bool `json:"enabled"`
	DAG        bool `json:"enable_dag"`
	Rulings    bool `json:"enable_rulings"`
	Dispatches bool `json:"enable_dispatches"`
	Guard      bool `json:"enable_label_guard"`
}

func (v settings) config(o, n string) domain.RepoConfig {
	return domain.RepoConfig{RepoID: v.RepoID, RequireCI: v.RequireCI, AutoMerge: v.AutoMerge, MaxReworkRounds: v.MaxReworkRounds, MergeStyle: v.MergeStyle, Owner: o, Repo: n, Paused: v.Paused, Enabled: v.Enabled, EnableDAG: v.DAG, EnableRulings: v.Rulings, EnableDispatches: v.Dispatches, EnableLabelGuard: v.Guard}
}
