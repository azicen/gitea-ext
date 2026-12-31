-- +goose Up
CREATE TABLE IF NOT EXISTS rulings (
    id integer PRIMARY KEY AUTOINCREMENT,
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
    created_at datetime NOT NULL,
    resolved_at datetime
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_rulings_owner_repo_seq ON rulings(owner, repo, seq);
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
    owner text NOT NULL,
    repo text NOT NULL,
    run_key text NOT NULL DEFAULT '',
    title text NOT NULL,
    agent_name text NOT NULL DEFAULT '',
    model_name text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'running',
    prompt_md text NOT NULL DEFAULT '',
    output_md text NOT NULL DEFAULT '',
    duration_ms integer NOT NULL DEFAULT 0,
    started_at datetime NOT NULL,
    finished_at datetime,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dispatch_runs_owner_repo ON dispatch_runs(owner, repo, created_at DESC);

CREATE TABLE IF NOT EXISTS dispatch_issues (
    dispatch_id integer NOT NULL REFERENCES dispatch_runs(id) ON DELETE CASCADE,
    issue_number integer NOT NULL,
    PRIMARY KEY (dispatch_id, issue_number)
);
CREATE INDEX IF NOT EXISTS idx_dispatch_issues_issue ON dispatch_issues(issue_number);

-- +goose Down
DROP TABLE IF EXISTS dispatch_issues;
DROP TABLE IF EXISTS dispatch_runs;
DROP TABLE IF EXISTS ruling_amendments;
DROP TABLE IF EXISTS ruling_issues;
DROP TABLE IF EXISTS rulings;
