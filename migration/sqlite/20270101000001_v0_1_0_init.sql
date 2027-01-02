-- +goose Up
CREATE TABLE IF NOT EXISTS repo_configs (
    repo_id integer PRIMARY KEY,
    owner text NOT NULL DEFAULT '',
    repo text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT 0,
    paused boolean NOT NULL DEFAULT 0,
    enable_dag boolean NOT NULL DEFAULT 1,
    enable_rulings boolean NOT NULL DEFAULT 1,
    enable_dispatches boolean NOT NULL DEFAULT 1,
    enable_label_guard boolean NOT NULL DEFAULT 1,
    auto_merge boolean NOT NULL DEFAULT 1,
    require_ci boolean NOT NULL DEFAULT 0,
    max_rework_rounds integer NOT NULL DEFAULT 3,
    merge_style text NOT NULL DEFAULT 'squash',
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS rulings (
    id integer PRIMARY KEY AUTOINCREMENT,
    repo_id integer NOT NULL DEFAULT 0,
    owner text NOT NULL,
    repo text NOT NULL,
    seq integer NOT NULL,
    code text NOT NULL,
    title text NOT NULL,
    category text NOT NULL,
    status text NOT NULL,
    arbiter text NOT NULL DEFAULT '',
    body_md text NOT NULL DEFAULT '',
    user_decision_md text NOT NULL DEFAULT '',
    override_tier text NOT NULL DEFAULT '',
    override_agent text NOT NULL DEFAULT '',
    created_at datetime NOT NULL,
    resolved_at datetime
);
CREATE INDEX IF NOT EXISTS idx_rulings_repo_id ON rulings(repo_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_rulings_repo_id_seq ON rulings(repo_id, seq) WHERE repo_id > 0;
CREATE INDEX IF NOT EXISTS idx_rulings_owner_repo_status ON rulings(owner, repo, status);

CREATE TABLE IF NOT EXISTS ruling_issues (
    ruling_id integer NOT NULL REFERENCES rulings(id) ON DELETE CASCADE,
    issue_number integer NOT NULL,
    PRIMARY KEY (ruling_id, issue_number)
);
CREATE INDEX IF NOT EXISTS idx_ruling_issues_issue ON ruling_issues(issue_number);

CREATE TABLE IF NOT EXISTS ruling_amendments (
    id integer PRIMARY KEY AUTOINCREMENT,
    ruling_id integer NOT NULL REFERENCES rulings(id) ON DELETE CASCADE,
    author text NOT NULL DEFAULT '',
    body_md text NOT NULL,
    created_at datetime NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ruling_amendments_ruling ON ruling_amendments(ruling_id);

CREATE TABLE IF NOT EXISTS dispatch_runs (
    id integer PRIMARY KEY AUTOINCREMENT,
    repo_id integer NOT NULL DEFAULT 0,
    owner text NOT NULL,
    repo text NOT NULL,
    run_key text NOT NULL DEFAULT '',
    title text NOT NULL,
    agent_name text NOT NULL DEFAULT '',
    gitea_username text NOT NULL DEFAULT '',
    harness text NOT NULL DEFAULT '',
    model_name text NOT NULL DEFAULT '',
    role text NOT NULL DEFAULT 'executor',
    tier text NOT NULL DEFAULT 'medium',
    effort text NOT NULL DEFAULT '',
    runner_id text NOT NULL DEFAULT '',
    branch text NOT NULL DEFAULT '',
    pr_number integer NOT NULL DEFAULT 0,
    pr_url text NOT NULL DEFAULT '',
    stage text NOT NULL DEFAULT '',
    rework_round integer NOT NULL DEFAULT 0,
    preferred_agent text NOT NULL DEFAULT '',
    exclude_agent text NOT NULL DEFAULT '',
    review_verdict text NOT NULL DEFAULT '',
    merge_sha text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'running',
    prompt_md text NOT NULL DEFAULT '',
    output_md text NOT NULL DEFAULT '',
    duration_ms integer NOT NULL DEFAULT 0,
    lease_expires_at datetime,
    started_at datetime NOT NULL,
    finished_at datetime,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dispatch_runs_repo_id ON dispatch_runs(repo_id);
CREATE INDEX IF NOT EXISTS idx_dispatch_runs_owner_repo ON dispatch_runs(owner, repo, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_dispatch_runs_status_agent ON dispatch_runs(status, agent_name);

CREATE TABLE IF NOT EXISTS dispatch_issues (
    dispatch_id integer NOT NULL REFERENCES dispatch_runs(id) ON DELETE CASCADE,
    issue_number integer NOT NULL,
    PRIMARY KEY (dispatch_id, issue_number)
);
CREATE INDEX IF NOT EXISTS idx_dispatch_issues_issue ON dispatch_issues(issue_number);

CREATE TABLE IF NOT EXISTS agent_runners (
    runner_id text PRIMARY KEY,
    harnesses_json text NOT NULL DEFAULT '[]',
    last_heartbeat_at datetime NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL
);

CREATE TABLE IF NOT EXISTS agents (
    name text PRIMARY KEY,
    gitea_username text NOT NULL DEFAULT '',
    harness text NOT NULL,
    model text NOT NULL DEFAULT '',
    effort text NOT NULL DEFAULT '',
    roles_json text NOT NULL DEFAULT '["executor"]',
    tiers_json text NOT NULL DEFAULT '["simple","medium","hard"]',
    max_concurrency integer NOT NULL DEFAULT 1,
    priority integer NOT NULL DEFAULT 0,
    enabled boolean NOT NULL DEFAULT 1,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS gitea_account_tokens (
    username text PRIMARY KEY,
    token text NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS gitea_account_tokens;
DROP TABLE IF EXISTS agents;
DROP TABLE IF EXISTS agent_runners;
DROP TABLE IF EXISTS dispatch_issues;
DROP TABLE IF EXISTS dispatch_runs;
DROP TABLE IF EXISTS ruling_amendments;
DROP TABLE IF EXISTS ruling_issues;
DROP TABLE IF EXISTS rulings;
DROP TABLE IF EXISTS repo_configs;
