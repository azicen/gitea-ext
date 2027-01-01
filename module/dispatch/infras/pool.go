package infras

import (
	"context"
	"encoding/json"
	"gitea-ext/module/dispatch/domain"
	"gorm.io/gorm"
	"time"
)

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }
func (r *Repository) RegisterRunner(ctx context.Context, id string, caps []domain.RunnerCapability) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := tx.Exec(`INSERT INTO agent_runners(runner_id,capabilities_json,last_heartbeat_at,created_at,updated_at)
 VALUES(?,?,?,?,?) ON CONFLICT(runner_id) DO UPDATE SET capabilities_json=excluded.capabilities_json,
 last_heartbeat_at=excluded.last_heartbeat_at,updated_at=excluded.updated_at`, id, jsonText(caps), now, now, now).Error; err != nil {
			return err
		}
		for _, c := range caps {
			if err := tx.Exec(`INSERT INTO agent_slots(name,gitea_username,roles_json,tiers_json,max_concurrency,default_model,default_effort,updated_at)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(name) DO NOTHING`, c.Agent, c.Agent, jsonText(c.Roles), jsonText(c.Tiers), c.MaxConcurrency, c.DefaultModel, c.DefaultEffort, now).Error; err != nil {
				return err
			}
		}
		return nil
	})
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
		RunnerID         string
		CapabilitiesJSON string
		LastHeartbeatAt  time.Time
	}
	if err := db.Table("agent_runners").Order("runner_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.AgentRunner, len(rows))

	for i, v := range rows {
		out[i] = domain.AgentRunner{RunnerID: v.RunnerID, LastHeartbeatAt: v.LastHeartbeatAt, Online: !v.LastHeartbeatAt.Before(cutoff)}
		if err := json.Unmarshal([]byte(v.CapabilitiesJSON), &out[i].Capabilities); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (r *Repository) UpsertSlot(ctx context.Context, s domain.AgentSlot) error {
	return r.db.WithContext(ctx).Exec(`INSERT INTO agent_slots(name,gitea_username,roles_json,tiers_json,max_concurrency,enabled,default_model,default_effort,priority,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(name) DO UPDATE SET gitea_username=excluded.gitea_username,roles_json=excluded.roles_json,tiers_json=excluded.tiers_json,max_concurrency=excluded.max_concurrency,
 enabled=excluded.enabled,default_model=excluded.default_model,default_effort=excluded.default_effort,priority=excluded.priority,updated_at=excluded.updated_at`,
		s.Name, s.GiteaUsername, jsonText(s.Roles), jsonText(s.Tiers), s.MaxConcurrency, s.Enabled, s.DefaultModel, s.DefaultEffort, s.Priority, time.Now().UTC()).Error
}

// Write first so SQLite serializes capacity checks with other claims.
func reclaim(tx *gorm.DB, now time.Time) error {
	return tx.Exec(`UPDATE dispatch_runs SET status='failed',finished_at=?,updated_at=?,output_md=COALESCE(output_md,'')||?
 WHERE status='running' AND lease_expires_at IS NOT NULL AND lease_expires_at<?`, now, now, "\nRunner lease expired (租约超时)", now).Error
}
func (r *Repository) ListSlots(ctx context.Context) (out []domain.AgentSlot, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := reclaim(tx, now); err != nil {
			return err
		}
		var rows []struct {
			Name, GiteaUsername, RolesJSON, TiersJSON, DefaultModel, DefaultEffort string
			MaxConcurrency, Priority, Occupied, OnlineRunners                      int
			Enabled                                                                bool
			UpdatedAt                                                              time.Time
		}
		if err := tx.Raw(`SELECT s.*,
 (SELECT count(*) FROM dispatch_runs WHERE status='running' AND agent_name=s.name) occupied,
 (SELECT count(*) FROM agent_runners r WHERE r.last_heartbeat_at>=? AND EXISTS
 (SELECT 1 FROM json_each(r.capabilities_json) c WHERE json_extract(c.value,'$.agent')=s.name)) online_runners
 FROM agent_slots s ORDER BY priority DESC,name`, now.Add(-90*time.Second)).Scan(&rows).Error; err != nil {
			return err
		}
		runners, err := listRunners(tx, now.Add(-90*time.Second))
		if err != nil {
			return err
		}
		out = make([]domain.AgentSlot, len(rows))
		for i, v := range rows {
			out[i] = domain.AgentSlot{Name: v.Name, GiteaUsername: v.GiteaUsername, MaxConcurrency: v.MaxConcurrency, Enabled: v.Enabled, DefaultModel: v.DefaultModel, DefaultEffort: v.DefaultEffort, Priority: v.Priority, Occupied: v.Occupied, OnlineRunners: v.OnlineRunners, UpdatedAt: v.UpdatedAt}
			out[i].CollectOptions(runners)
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
		// Prefer any eligible pair over a blocked pair, then FIFO and slot priority.
		var pick struct {
			ID                                int64
			Name, DefaultModel, DefaultEffort string
			Available                         bool
		}
		q := tx.Raw(`SELECT d.id,s.name,s.default_model,s.default_effort,
 (s.enabled=1 AND (SELECT count(*) FROM dispatch_runs WHERE status='running' AND agent_name=s.name)<s.max_concurrency) available
 FROM json_each(?) a JOIN agent_slots s ON s.name=a.value
 JOIN dispatch_runs d ON d.status='queued' AND (d.preferred_agent=s.name OR (d.preferred_agent='' AND (d.agent_name='' OR d.agent_name=s.name)))
 WHERE EXISTS (SELECT 1 FROM json_each(s.roles_json) role WHERE role.value=d.role)
 AND (d.preferred_agent<>'' OR d.agent_name<>'' OR EXISTS (
   SELECT 1 FROM json_each(s.tiers_json) tier WHERE tier.value=COALESCE(NULLIF(d.tier,''),'medium')
 ))
 ORDER BY available DESC,d.created_at,d.id,(s.name=d.exclude_agent),s.priority DESC,s.name ASC LIMIT 1`, jsonText(in.Agents)).Scan(&pick)
		if q.Error != nil || q.RowsAffected == 0 {
			return q.Error
		}
		if !pick.Available {
			busy = true
			return nil
		}
		if err := affected(tx.Exec(`UPDATE dispatch_runs SET status='running',runner_id=?,agent_name=?,
 model_name=COALESCE(NULLIF(model_name,''),?),effort=COALESCE(NULLIF(effort,''),?),
 stage=CASE WHEN stage IN ('reworking','rebasing','escalated','reviewing') THEN stage ELSE 'coding' END,started_at=?,updated_at=?,finished_at=NULL,lease_expires_at=? WHERE id=? AND status='queued'`,
			in.RunnerID, pick.Name, pick.DefaultModel, pick.DefaultEffort, now, now, expiry(now, in.LeaseSeconds), pick.ID)); err != nil {
			return err
		}
		var e error
		item, e = NewRepository(tx).Get(ctx, pick.ID)
		return e
	})
	if err != nil {
		return nil, err
	}
	if busy {
		return nil, domain.ErrSlotBusy
	}
	return item, nil
}
func (r *Repository) HeartbeatDispatch(ctx context.Context, id int64, runner, stage string, seconds int) error {
	now := time.Now().UTC()
	return affected(r.db.WithContext(ctx).Exec(`UPDATE dispatch_runs SET stage=COALESCE(NULLIF(?,''),stage),lease_expires_at=?,updated_at=?
 WHERE id=? AND runner_id=? AND status='running' AND (lease_expires_at IS NULL OR lease_expires_at>=?)`, stage, expiry(now, seconds), now, id, runner, now))
}
