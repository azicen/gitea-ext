package infras

import "time"

type RepoConfigModel struct {
	RepoID          int64 `gorm:"primaryKey;autoIncrement:false" json:"repo_id"`
	RequireCI       bool
	AutoMerge       bool
	MaxReworkRounds int
	MergeStyle      string

	Owner            string
	Repo             string
	Paused           bool `gorm:"not null;default:false" json:"paused"`
	Enabled          bool
	EnableDAG        bool
	EnableRulings    bool
	EnableDispatches bool
	EnableLabelGuard bool
	UpdatedAt        time.Time
}

func (RepoConfigModel) TableName() string { return "repo_configs" }
