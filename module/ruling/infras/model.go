package infras

import "gitea-ext/module/ruling/domain"

type record domain.Ruling

func (record) TableName() string { return "rulings" }

type issue struct {
	ParentID    int64 `gorm:"column:ruling_id"`
	IssueNumber int64
}

func (issue) TableName() string { return "ruling_issues" }

type amendment domain.Amendment

func (amendment) TableName() string { return "ruling_amendments" }
