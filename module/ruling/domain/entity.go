package domain

import (
	"errors"
	"time"
)

var ErrNotFound = errors.New("record not found")
var ErrInvalid = errors.New("invalid input")
var ErrConflict = errors.New("ruling already resolved")

const (
	CategoryAutoRuled = "auto_ruled"
	CategoryNeedsUser = "needs_user"
	CategoryAdopted   = "adopted"
	StatusPending     = "pending"
	StatusResolved    = "resolved"
)

type Amendment struct {
	ID        int64     `json:"id"`
	RulingID  int64     `json:"ruling_id"`
	Author    string    `json:"author"`
	BodyMD    string    `json:"body_md"`
	CreatedAt time.Time `json:"created_at"`
}
type DecideInput struct {
	OverrideTier  string `json:"override_tier"`
	OverrideAgent string `json:"override_agent"`
	DecisionMD    string `json:"decision_md"`
	Category      string `json:"category"`
}
type AmendmentInput struct {
	Author string `json:"author"`
	BodyMD string `json:"body_md"`
}

type Ruling struct {
	OverrideTier   string      `json:"override_tier"`
	OverrideAgent  string      `json:"override_agent"`
	ID             int64       `json:"id"`
	RepoID         int64       `json:"repo_id"`
	Owner          string      `json:"owner"`
	Repo           string      `json:"repo"`
	Title          string      `json:"title"`
	Category       string      `json:"category"`
	Arbiter        string      `json:"arbiter"`
	BodyMD         string      `json:"body_md"`
	IssueNumbers   []int64     `json:"issue_numbers" gorm:"-"`
	CreatedAt      time.Time   `json:"created_at"`
	Seq            int64       `json:"seq"`
	Code           string      `json:"code"`
	Status         string      `json:"status"`
	UserDecisionMD string      `json:"user_decision_md"`
	AmendmentCount int         `json:"amendment_count" gorm:"-"`
	Amendments     []Amendment `json:"amendments" gorm:"-"`
	ResolvedAt     *time.Time  `json:"resolved_at"`
}
type CreateInput struct {
	OverrideTier  string  `json:"override_tier"`
	OverrideAgent string  `json:"override_agent"`
	RepoID        int64   `json:"repo_id"`
	Owner         string  `json:"owner"`
	Repo          string  `json:"repo"`
	Title         string  `json:"title"`
	Category      string  `json:"category"`
	Arbiter       string  `json:"arbiter"`
	BodyMD        string  `json:"body_md"`
	IssueNumbers  []int64 `json:"issue_numbers" gorm:"-"`
}
type ListFilter struct {
	RepoID      int64  `json:"repo_id"`
	Owner       string `json:"owner"`
	Repo        string `json:"repo"`
	IssueNumber int64  `json:"issue_number"`
	Status      string `json:"status"`
	Category    string `json:"category"`
}
