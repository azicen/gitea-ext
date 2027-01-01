package infras

import "time"

type RepoConfigModel struct {
	AutoMerge       bool
	MaxReworkRounds int
	MergeStyle      string

	Owner            string `gorm:"uniqueIndex:idx_repo_configs_owner_repo"`
	Repo             string `gorm:"uniqueIndex:idx_repo_configs_owner_repo"`
	Enabled          bool
	EnableDAG        bool
	EnableRulings    bool
	EnableDispatches bool
	EnableLabelGuard bool
	UpdatedAt        time.Time
}

func (RepoConfigModel) TableName() string { return "repo_configs" }
