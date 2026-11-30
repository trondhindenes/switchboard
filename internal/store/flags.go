package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/go-feature-flag-admin/goff-admin/internal/compiler"
	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

const flagColumns = `id, key, name, description, type, variations, tags, archived, client_side, created_at, updated_at`

func scanFlag(r pgx.CollectableRow) (model.Flag, error) {
	var f model.Flag
	var variations []byte
	err := r.Scan(&f.ID, &f.Key, &f.Name, &f.Description, &f.Type, &variations, &f.Tags, &f.Archived, &f.ClientSide, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(variations, &f.Variations); err != nil {
		return f, err
	}
	if f.Tags == nil {
		f.Tags = []string{}
	}
	return f, nil
}

func (s *Store) ListFlags(ctx context.Context, includeArchived bool) ([]model.Flag, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+flagColumns+` FROM flags WHERE $1 OR NOT archived ORDER BY key`, includeArchived)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanFlag)
}

func (s *Store) GetFlag(ctx context.Context, key string) (model.Flag, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+flagColumns+` FROM flags WHERE key = $1`, key)
	if err != nil {
		return model.Flag{}, err
	}
	f, err := pgx.CollectExactlyOneRow(rows, scanFlag)
	return f, mapErr(err)
}

func (s *Store) CreateFlag(ctx context.Context, actor string, f model.Flag) (model.Flag, error) {
	if f.Tags == nil {
		f.Tags = []string{}
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO flags (key, name, description, type, variations, tags, client_side)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, created_at, updated_at`,
			f.Key, f.Name, f.Description, f.Type, mustJSON(f.Variations), f.Tags, f.ClientSide).Scan(&f.ID, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "flag.created", EntityType: "flag", EntityKey: f.Key, Details: mustJSON(f)})
	})
	return f, mapErr(err)
}

// UpdateFlag updates the environment-independent parts of a flag. The type is immutable.
func (s *Store) UpdateFlag(ctx context.Context, actor string, f model.Flag) (model.Flag, error) {
	if f.Tags == nil {
		f.Tags = []string{}
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE flags SET name = $2, description = $3, variations = $4, tags = $5, archived = $6, client_side = $7, updated_at = now()
			WHERE key = $1 RETURNING `+flagColumns, f.Key, f.Name, f.Description, mustJSON(f.Variations), f.Tags, f.Archived, f.ClientSide)
		if err != nil {
			return err
		}
		updated, err := pgx.CollectExactlyOneRow(rows, scanFlag)
		if err != nil {
			return err
		}
		f = updated
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "flag.updated", EntityType: "flag", EntityKey: f.Key, Details: mustJSON(f)})
	})
	return f, mapErr(err)
}

// DeleteFlag permanently removes an archived flag. Published configuration is
// only affected by the next deployment.
func (s *Store) DeleteFlag(ctx context.Context, actor, key string) error {
	return mapErr(s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM flags WHERE key = $1 AND archived`, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "flag.deleted", EntityType: "flag", EntityKey: key})
	}))
}

func scanFlagEnv(r pgx.CollectableRow) (model.FlagEnvironment, error) {
	var fe model.FlagEnvironment
	var rules, serve []byte
	if err := r.Scan(&fe.FlagKey, &fe.EnvironmentKey, &fe.Enabled, &fe.TrackEvents, &rules, &serve, &fe.UpdatedAt); err != nil {
		return fe, err
	}
	if err := json.Unmarshal(rules, &fe.Rules); err != nil {
		return fe, err
	}
	if fe.Rules == nil {
		fe.Rules = []model.Rule{}
	}
	return fe, json.Unmarshal(serve, &fe.DefaultServe)
}

const flagEnvSelect = `SELECT f.key, e.key, fe.enabled, fe.track_events, fe.rules, fe.default_serve, fe.updated_at
	FROM flag_environments fe JOIN flags f ON f.id = fe.flag_id JOIN environments e ON e.id = fe.environment_id`

// FlagEnvironments returns the targeting of one flag in every environment,
// filling in defaults for environments it was never configured in.
func (s *Store) FlagEnvironments(ctx context.Context, f model.Flag) (map[string]model.FlagEnvironment, error) {
	envs, err := s.ListEnvironments(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, flagEnvSelect+` WHERE f.key = $1`, f.Key)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanFlagEnv)
	if err != nil {
		return nil, err
	}
	out := map[string]model.FlagEnvironment{}
	for _, fe := range list {
		out[fe.EnvironmentKey] = fe
	}
	for _, e := range envs {
		if _, ok := out[e.Key]; !ok {
			d := compiler.DefaultFlagEnvironment(f)
			d.EnvironmentKey = e.Key
			out[e.Key] = d
		}
	}
	return out, nil
}

// EnvironmentFlagConfigs returns all stored targeting for an environment, keyed by flag key.
func (s *Store) EnvironmentFlagConfigs(ctx context.Context, envKey string) (map[string]model.FlagEnvironment, error) {
	rows, err := s.pool.Query(ctx, flagEnvSelect+` WHERE e.key = $1`, envKey)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanFlagEnv)
	if err != nil {
		return nil, err
	}
	out := make(map[string]model.FlagEnvironment, len(list))
	for _, fe := range list {
		out[fe.FlagKey] = fe
	}
	return out, nil
}

func (s *Store) PutFlagEnvironment(ctx context.Context, actor string, fe model.FlagEnvironment) (model.FlagEnvironment, error) {
	if fe.Rules == nil {
		fe.Rules = []model.Rule{}
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO flag_environments (flag_id, environment_id, enabled, track_events, rules, default_serve, updated_at)
			SELECT f.id, e.id, $3, $4, $5, $6, now() FROM flags f, environments e WHERE f.key = $1 AND e.key = $2
			ON CONFLICT (flag_id, environment_id) DO UPDATE SET
				enabled = EXCLUDED.enabled, track_events = EXCLUDED.track_events, rules = EXCLUDED.rules,
				default_serve = EXCLUDED.default_serve, updated_at = now()
			RETURNING updated_at`,
			fe.FlagKey, fe.EnvironmentKey, fe.Enabled, fe.TrackEvents, mustJSON(fe.Rules), mustJSON(fe.DefaultServe)).Scan(&fe.UpdatedAt)
		if err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "flag.targeting_updated", EntityType: "flag",
			EntityKey: fe.FlagKey, EnvironmentKey: fe.EnvironmentKey, Details: mustJSON(fe)})
	})
	return fe, mapErr(err)
}

// Segments --------------------------------------------------------------------

func scanSegment(r pgx.CollectableRow) (model.Segment, error) {
	var s model.Segment
	var conds []byte
	if err := r.Scan(&s.ID, &s.Key, &s.Name, &s.Description, &s.Match, &conds, &s.UpdatedAt); err != nil {
		return s, err
	}
	if err := json.Unmarshal(conds, &s.Conditions); err != nil {
		return s, err
	}
	if s.Conditions == nil {
		s.Conditions = []model.Condition{}
	}
	return s, nil
}

func (s *Store) ListSegments(ctx context.Context) ([]model.Segment, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, key, name, description, match, conditions, updated_at FROM segments ORDER BY key`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSegment)
}

func (s *Store) SegmentMap(ctx context.Context) (map[string]model.Segment, error) {
	list, err := s.ListSegments(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string]model.Segment, len(list))
	for _, seg := range list {
		m[seg.Key] = seg
	}
	return m, nil
}

func (s *Store) UpsertSegment(ctx context.Context, actor string, seg model.Segment) (model.Segment, error) {
	if seg.Conditions == nil {
		seg.Conditions = []model.Condition{}
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO segments (key, name, description, match, conditions, updated_at)
			VALUES ($1, $2, $3, $4, $5, now())
			ON CONFLICT (key) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description,
				match = EXCLUDED.match, conditions = EXCLUDED.conditions, updated_at = now()
			RETURNING id, updated_at`, seg.Key, seg.Name, seg.Description, seg.Match, mustJSON(seg.Conditions)).Scan(&seg.ID, &seg.UpdatedAt); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "segment.saved", EntityType: "segment", EntityKey: seg.Key, Details: mustJSON(seg)})
	})
	return seg, mapErr(err)
}

// SegmentUsage lists "flag/environment" pairs whose rules reference the segment.
func (s *Store) SegmentUsage(ctx context.Context, key string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT f.key || ' (' || e.key || ')'
		FROM flag_environments fe JOIN flags f ON f.id = fe.flag_id JOIN environments e ON e.id = fe.environment_id
		WHERE fe.rules @> $1 ORDER BY 1`, mustJSON([]map[string]any{{"conditions": []map[string]string{{"segment": key}}}}))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Store) DeleteSegment(ctx context.Context, actor, key string) error {
	return mapErr(s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM segments WHERE key = $1`, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "segment.deleted", EntityType: "segment", EntityKey: key})
	}))
}

// Context attributes ------------------------------------------------------------

func (s *Store) ListContextAttributes(ctx context.Context) ([]model.ContextAttribute, error) {
	rows, err := s.pool.Query(ctx, `SELECT name, type, description FROM context_attributes ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[model.ContextAttribute])
}

func (s *Store) UpsertContextAttribute(ctx context.Context, actor string, a model.ContextAttribute) error {
	return mapErr(s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO context_attributes (name, type, description) VALUES ($1, $2, $3)
			ON CONFLICT (name) DO UPDATE SET type = EXCLUDED.type, description = EXCLUDED.description`, a.Name, a.Type, a.Description); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "attribute.saved", EntityType: "attribute", EntityKey: a.Name, Details: mustJSON(a)})
	}))
}

func (s *Store) DeleteContextAttribute(ctx context.Context, actor, name string) error {
	return mapErr(s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM context_attributes WHERE name = $1`, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "attribute.deleted", EntityType: "attribute", EntityKey: name})
	}))
}
