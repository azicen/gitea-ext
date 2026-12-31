package domain

import (
	"errors"
	"time"
)

var ErrNotFound = errors.New("record not found")
var ErrInvalid = errors.New("invalid input")

const (
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusBlocked   = "blocked"
)

type UpdateInput struct {
	Status     *string    `json:"status"`
	OutputMD   *string    `json:"output_md"`
	DurationMs *int64     `json:"duration_ms"`
	FinishedAt *time.Time `json:"finished_at"`
}

type DispatchRun struct {
	ID           int64      `json:"id"`
	Owner        string     `json:"owner"`
	Repo         string     `json:"repo"`
	Title        string     `json:"title"`
	RunKey       string     `json:"run_key"`
	AgentName    string     `json:"agent_name"`
	ModelName    string     `json:"model_name"`
	Status       string     `json:"status"`
	PromptMD     string     `json:"prompt_md"`
	OutputMD     string     `json:"output_md"`
	DurationMs   int64      `json:"duration_ms"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	IssueNumbers []int64    `json:"issue_numbers" gorm:"-"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}
type CreateInput struct {
	Owner        string     `json:"owner"`
	Repo         string     `json:"repo"`
	Title        string     `json:"title"`
	RunKey       string     `json:"run_key"`
	AgentName    string     `json:"agent_name"`
	ModelName    string     `json:"model_name"`
	Status       string     `json:"status"`
	PromptMD     string     `json:"prompt_md"`
	OutputMD     string     `json:"output_md"`
	DurationMs   int64      `json:"duration_ms"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	IssueNumbers []int64    `json:"issue_numbers" gorm:"-"`
}
type ListFilter struct {
	Owner       string `json:"owner"`
	Repo        string `json:"repo"`
	IssueNumber int64  `json:"issue_number"`
	Status      string `json:"status"`
	Agent       string `json:"agent"`
}
