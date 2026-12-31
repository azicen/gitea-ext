package interfaces

import (
	"gitea-ext/module/repo/domain"
)

type settings struct {
	Enabled    bool `json:"enabled"`
	DAG        bool `json:"enable_dag"`
	Rulings    bool `json:"enable_rulings"`
	Dispatches bool `json:"enable_dispatches"`
	Guard      bool `json:"enable_label_guard"`
}

func (v settings) config(o, n string) domain.RepoConfig {
	return domain.RepoConfig{Owner: o, Repo: n, Enabled: v.Enabled, EnableDAG: v.DAG, EnableRulings: v.Rulings, EnableDispatches: v.Dispatches, EnableLabelGuard: v.Guard}
}
