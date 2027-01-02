package domain

import (
	"errors"
	"time"
)

var ErrNotFound = errors.New("record not found")
var ErrSlotBusy = errors.New("dispatch lease lost")
var ErrInvalid = errors.New("invalid input")

const (
	StatusCancelled = "cancelled"
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusBlocked   = "blocked"
)

type UpdateInput struct {
	ReworkRound    *int    `json:"rework_round"`
	PreferredAgent *string `json:"preferred_agent"`
	ExcludeAgent   *string `json:"exclude_agent"`
	ReviewVerdict  *string `json:"review_verdict"`
	MergeSHA       *string `json:"merge_sha"`
	Tier           *string `json:"tier"`
	Effort         *string `json:"effort"`
	RunnerID       *string `json:"runner_id"`
	Branch         *string `json:"branch"`
	PRNumber       *int64  `json:"pr_number"`
	PRURL          *string `json:"pr_url"`
	Stage          *string `json:"stage"`
	ModelName      *string `json:"model_name"`

	Status     *string    `json:"status"`
	OutputMD   *string    `json:"output_md"`
	DurationMs *int64     `json:"duration_ms"`
	FinishedAt *time.Time `json:"finished_at"`
}

type AccountTokenSummary struct {
	Username  string    `json:"username"`
	UpdatedAt time.Time `json:"updated_at"`
}

type DispatchRun struct {
	GiteaToken     string     `json:"gitea_token,omitempty" gorm:"-"`
	ReworkRound    int        `json:"rework_round"`
	PreferredAgent string     `json:"preferred_agent"`
	ExcludeAgent   string     `json:"exclude_agent"`
	ReviewVerdict  string     `json:"review_verdict"`
	MergeSHA       string     `json:"merge_sha"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at"`
	Effort         string     `json:"effort"`
	RunnerID       string     `json:"runner_id"`
	Branch         string     `json:"branch"`
	PRNumber       int64      `json:"pr_number"`
	PRURL          string     `json:"pr_url"`
	Stage          string     `json:"stage"`
	Tier           string     `json:"tier"`
	Role           string     `json:"role"`

	ID            int64      `json:"id"`
	RepoID        int64      `json:"repo_id"`
	Owner         string     `json:"owner"`
	Repo          string     `json:"repo"`
	Title         string     `json:"title"`
	RunKey        string     `json:"run_key"`
	Harness       string     `json:"harness"`
	GiteaUsername string     `json:"gitea_username,omitempty"`
	AgentName     string     `json:"agent_name"`
	ModelName     string     `json:"model_name"`
	Status        string     `json:"status"`
	PromptMD      string     `json:"prompt_md"`
	OutputMD      string     `json:"output_md"`
	DurationMs    int64      `json:"duration_ms"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	IssueNumbers  []int64    `json:"issue_numbers" gorm:"-"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}
type CreateInput struct {
	ReworkRound    int    `json:"rework_round"`
	PreferredAgent string `json:"preferred_agent"`
	ExcludeAgent   string `json:"exclude_agent"`
	ReviewVerdict  string `json:"review_verdict"`
	MergeSHA       string `json:"merge_sha"`
	Effort         string `json:"effort"`
	RunnerID       string `json:"runner_id"`
	Branch         string `json:"branch"`
	PRNumber       int64  `json:"pr_number"`
	PRURL          string `json:"pr_url"`
	Stage          string `json:"stage"`
	Tier           string `json:"tier"`
	Role           string `json:"role"`

	RepoID       int64      `json:"repo_id"`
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
	RepoID      int64  `json:"repo_id"`
	Owner       string `json:"owner"`
	Repo        string `json:"repo"`
	IssueNumber int64  `json:"issue_number"`
	Status      string `json:"status"`
	Agent       string `json:"agent"`
}
