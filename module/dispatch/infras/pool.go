package infras

import (
	"context"
	"encoding/json"
	"gitea-ext/module/dispatch/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"strings"
	"time"
)

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }
func (r *Repository) RegisterRunner(ctx context.Context, id string, caps []domain.RunnerHarness) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Exec(`INSERT INTO agent_runners(runner_id,harnesses_json,last_heartbeat_at,created_at,updated_at)
 VALUES(?,?,?,?,?) ON CONFLICT(runner_id) DO UPDATE SET harnesses_json=excluded.harnesses_json,
 last_heartbeat_at=excluded.last_heartbeat_at,updated_at=excluded.updated_at`, id, jsonText(caps), now, now, now).Error
}
func affected(q *gorm.DB) error {
	if q.Error != nil {
		return q.Error
	}
	if q.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}
func (r *Repository) HeartbeatRunner(ctx context.Context, id string) error {
	now := time.Now().UTC()
	return affected(r.db.WithContext(ctx).Exec("UPDATE agent_runners SET last_heartbeat_at=?, updated_at=? WHERE runner_id=?", now, now, id))
}
func (r *Repository) ListRunners(ctx context.Context) ([]domain.AgentRunner, error) {
	return listRunners(r.db.WithContext(ctx), time.Now().UTC().Add(-90*time.Second))
}

func listRunners(db *gorm.DB, cutoff time.Time) ([]domain.AgentRunner, error) {
	var rows []struct {
		RunnerID                              string
		HarnessesJSON                         string
		CreatedAt, UpdatedAt, LastHeartbeatAt time.Time
	}
	if err := db.Table("agent_runners").Order("runner_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.AgentRunner, len(rows))

	for i, v := range rows {
		out[i] = domain.AgentRunner{ID: v.RunnerID, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, LastHeartbeatAt: v.LastHeartbeatAt, Online: !v.LastHeartbeatAt.Before(cutoff)}
		if err := json.Unmarshal([]byte(v.HarnessesJSON), &out[i].Harnesses); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (r *Repository) UpsertAgent(ctx context.Context, s domain.Agent) error {
	return r.db.WithContext(ctx).Exec(`INSERT INTO agents(harness,name,gitea_username,roles_json,tiers_json,max_concurrency,enabled,model,effort,priority,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(name) DO UPDATE SET harness=excluded.harness, gitea_username=excluded.gitea_username,roles_json=excluded.roles_json,tiers_json=excluded.tiers_json,max_concurrency=excluded.max_concurrency,
 enabled=excluded.enabled,model=excluded.model,effort=excluded.effort,priority=excluded.priority,updated_at=excluded.updated_at`,
		s.Harness, s.Name, s.GiteaUsername, jsonText(s.Roles), jsonText(s.Tiers), s.MaxConcurrency, s.Enabled, s.Model, s.Effort, s.Priority, time.Now().UTC()).Error
}

// Write first so SQLite serializes capacity checks with other claims.
func reclaim(tx *gorm.DB, now time.Time) error {
	return tx.Exec(`UPDATE dispatch_runs SET status='failed',finished_at=?,updated_at=?,output_md=COALESCE(output_md,'')||?
 WHERE status='running' AND lease_expires_at IS NOT NULL AND lease_expires_at<?`, now, now, "\nRunner lease expired (租约超时)", now).Error
}
func (r *Repository) ListAgents(ctx context.Context) (out []domain.Agent, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := reclaim(tx, now); err != nil {
			return err
		}
		var rows []struct {
			Harness, Name, GiteaUsername, RolesJSON, TiersJSON, Model, Effort string
			MaxConcurrency, Priority, Occupied, OnlineRunners                 int
			Enabled                                                           bool
			CreatedAt, UpdatedAt                                              time.Time
		}
		if err := tx.Raw(`SELECT s.*,
 (SELECT count(*) FROM dispatch_runs WHERE status='running' AND agent_name=s.name) occupied,
 (SELECT count(*) FROM agent_runners r WHERE r.last_heartbeat_at>=? AND EXISTS
 (SELECT 1 FROM json_each(r.harnesses_json) c WHERE json_extract(c.value,'$.name')=s.harness)) online_runners
 FROM agents s ORDER BY priority DESC,name`, now.Add(-90*time.Second)).Scan(&rows).Error; err != nil {
			return err
		}
		out = make([]domain.Agent, len(rows))
		for i, v := range rows {
			out[i] = domain.Agent{CreatedAt: v.CreatedAt, Harness: v.Harness, Name: v.Name, GiteaUsername: v.GiteaUsername, MaxConcurrency: v.MaxConcurrency, Enabled: v.Enabled, Model: v.Model, Effort: v.Effort, Priority: v.Priority, Occupied: v.Occupied, OnlineRunners: v.OnlineRunners, UpdatedAt: v.UpdatedAt}

			if v.Enabled {
				out[i].Free = max(0, v.MaxConcurrency-v.Occupied)
			}
			if err := json.Unmarshal([]byte(v.TiersJSON), &out[i].Tiers); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(v.RolesJSON), &out[i].Roles); err != nil {
				return err
			}
		}
		return nil
	})
	return
}
func expiry(now time.Time, seconds int) time.Time {
	if seconds <= 0 {
		seconds = 120
	}
	return now.Add(time.Duration(seconds) * time.Second)
}
func (r *Repository) ClaimDispatch(ctx context.Context, in domain.ClaimInput) (item *domain.DispatchRun, err error) {
	busy := false
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := reclaim(tx, now); err != nil {
			return err
		}
		// Prefer any eligible pair over a blocked pair, then FIFO and agent priority.
		var pick struct {
			ID                                          int64
			Harness, Name, GiteaUsername, Model, Effort string
			Available                                   bool
		}
		q := tx.Raw(`SELECT d.id,s.harness,s.name,s.gitea_username,s.model,s.effort,
 (s.enabled=1 AND (SELECT count(*) FROM dispatch_runs WHERE status='running' AND agent_name=s.name)<s.max_concurrency) available
 FROM json_each(?) a JOIN agents s ON s.harness=a.value
 JOIN dispatch_runs d ON d.status='queued' AND (d.preferred_agent=s.name OR (d.preferred_agent=''))
 WHERE NOT EXISTS (SELECT 1 FROM repo_configs c WHERE c.paused=1 AND (
   (d.repo_id>0 AND c.repo_id=d.repo_id) OR (d.repo_id=0 AND c.owner=d.owner AND c.repo=d.repo)))
 AND (d.stage <> 'reviewing' OR s.name <> d.exclude_agent)
 AND EXISTS (SELECT 1 FROM json_each(s.roles_json) role WHERE role.value=d.role)
 AND ((d.role<>'executor' AND d.tier='') OR EXISTS (
   SELECT 1 FROM json_each(s.tiers_json) tier WHERE tier.value=COALESCE(NULLIF(d.tier,''),'medium')
 ))
 ORDER BY available DESC,d.created_at,d.id,(s.name=d.exclude_agent),s.priority DESC,s.name ASC LIMIT 1`, jsonText(in.Harnesses)).Scan(&pick)
		if q.Error != nil || q.RowsAffected == 0 {
			return q.Error
		}
		if !pick.Available {
			busy = true
			return nil
		}
		if err := affected(tx.Exec(`UPDATE dispatch_runs SET status='running',runner_id=?,harness=?,agent_name=?,gitea_username=?,
 model_name=COALESCE(NULLIF(model_name,''),?),effort=COALESCE(NULLIF(effort,''),?),
 stage=CASE WHEN stage IN ('reworking','rebasing','escalated','reviewing') THEN stage ELSE 'coding' END,started_at=?,updated_at=?,finished_at=NULL,lease_expires_at=? WHERE id=? AND status='queued'`,
			in.RunnerID, pick.Harness, pick.Name, pick.GiteaUsername, pick.Model, pick.Effort, now, now, expiry(now, in.LeaseSeconds), pick.ID)); err != nil {
			return err
		}
		var e error
		repo := NewRepository(tx)
		item, e = repo.Get(ctx, pick.ID)
		if e == nil && item.GiteaUsername != "" {
			item.GiteaToken, e = repo.GetAccountToken(ctx, item.GiteaUsername)
		}
		return e
	})
	if err != nil {
		return nil, err
	}
	if busy {
		return nil, domain.ErrAgentBusy
	}
	return item, nil
}
func (r *Repository) HeartbeatDispatch(ctx context.Context, id int64, runner, stage string, seconds int) error {
	now := time.Now().UTC()
	q := r.db.WithContext(ctx).Exec(`UPDATE dispatch_runs SET stage=COALESCE(NULLIF(?,''),stage),lease_expires_at=?,updated_at=?
 WHERE id=? AND runner_id=? AND status='running' AND (lease_expires_at IS NULL OR lease_expires_at>=?)`, stage, expiry(now, seconds), now, id, runner, now)
	if q.Error == nil && q.RowsAffected == 0 {
		return domain.ErrSlotBusy
	}
	return q.Error
}

func (r *Repository) DeleteAgent(ctx context.Context, name string) error {
	return affected(r.db.WithContext(ctx).Exec("DELETE FROM agents WHERE name=?", name))
}
func (r *Repository) ListHarnesses(ctx context.Context) ([]domain.HarnessInfo, error) {
	db := r.db.WithContext(ctx)
	now := time.Now().UTC()
	if err := reclaim(db, now); err != nil {
		return nil, err
	}
	runners, err := listRunners(db, now.Add(-90*time.Second))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Harness  string
		Occupied int
	}
	if err := db.Raw("SELECT harness,count(*) occupied FROM dispatch_runs WHERE status='running' GROUP BY harness").Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, v := range rows {
		counts[v.Harness] = v.Occupied
	}
	return domain.AggregateHarnesses(runners, counts), nil
}

func accountKey(user string) string { return strings.ToLower(strings.TrimSpace(user)) }
func (r *Repository) ListAccountTokens(ctx context.Context) ([]domain.AccountTokenSummary, error) {
	items := []domain.AccountTokenSummary{}
	err := r.db.WithContext(ctx).Table("gitea_account_tokens").Select("username, updated_at").Order("username").Find(&items).Error
	return items, err
}
func (r *Repository) UpsertAccountToken(ctx context.Context, user, token string) (domain.AccountTokenSummary, error) {
	item := domain.AccountTokenSummary{Username: accountKey(user), UpdatedAt: time.Now().UTC()}
	db := r.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	err := db.Exec(`INSERT INTO gitea_account_tokens(username,token,updated_at) VALUES(?,?,?)
ON CONFLICT(username) DO UPDATE SET token=excluded.token,updated_at=excluded.updated_at`, item.Username, token, item.UpdatedAt).Error
	return item, err
}
func (r *Repository) DeleteAccountToken(ctx context.Context, user string) error {
	return r.db.WithContext(ctx).Exec("DELETE FROM gitea_account_tokens WHERE username=?", accountKey(user)).Error
}
func (r *Repository) GetAccountToken(ctx context.Context, user string) (string, error) {
	var row struct{ Token string }
	err := r.db.WithContext(ctx).Raw("SELECT token FROM gitea_account_tokens WHERE username=?", accountKey(user)).Scan(&row).Error
	return row.Token, err
}
