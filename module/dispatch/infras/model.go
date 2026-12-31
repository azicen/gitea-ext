package infras

import "gitea-ext/module/dispatch/domain"

type record domain.DispatchRun

func (record) TableName() string { return "dispatch_runs" }

type issue struct {
	ParentID    int64 `gorm:"column:dispatch_id"`
	IssueNumber int64
}

func (issue) TableName() string { return "dispatch_issues" }
