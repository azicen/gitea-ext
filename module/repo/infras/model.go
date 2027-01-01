package infras

import "time"

type RepoConfigModel struct {
	RepoID          int64 `gorm:"primaryKey;autoIncrement:false" json:"repo_id"`
	AutoMerge       bool
	MaxReworkRounds int
	MergeStyle      string

	Owner            string
	Repo             string
	Enabled          bool
	EnableDAG        bool
	EnableRulings    bool
	EnableDispatches bool
	EnableLabelGuard bool
	UpdatedAt        time.Time
}

func (RepoConfigModel) TableName() string { return "repo_configs" }
