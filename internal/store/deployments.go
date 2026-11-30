package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/go-feature-flag-admin/goff-admin/internal/compiler"
	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

const deploymentColumns = `d.id, e.key, d.version, d.comment, d.actor, d.status, d.rollback_of, d.created_at, d.confirmed_at,
	(SELECT count(*) FROM jsonb_object_keys(d.snapshot))`

func scanDeployment(r pgx.CollectableRow) (model.Deployment, error) {
	var d model.Deployment
	err := r.Scan(&d.ID, &d.EnvironmentKey, &d.Version, &d.Comment, &d.Actor, &d.Status, &d.RollbackOf,
		&d.CreatedAt, &d.ConfirmedAt, &d.FlagCount)
	return d, err
}

func (s *Store) ListDeployments(ctx context.Context, envKey string, limit int) ([]model.Deployment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `SELECT `+deploymentColumns+` FROM deployments d JOIN environments e ON e.id = d.environment_id
		WHERE e.key = $1 ORDER BY d.version DESC LIMIT $2`, envKey, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDeployment)
}

// GetDeployment returns one deployment including its snapshot. version 0 means the latest.
func (s *Store) GetDeployment(ctx context.Context, envKey string, version int) (model.Deployment, error) {
	return getDeployment(ctx, s.pool, envKey, version)
}

func getDeployment(ctx context.Context, q querier, envKey string, version int) (model.Deployment, error) {
	rows, err := q.Query(ctx, `SELECT `+deploymentColumns+`, d.snapshot FROM deployments d JOIN environments e ON e.id = d.environment_id
		WHERE e.key = $1 AND ($2 = 0 OR d.version = $2) ORDER BY d.version DESC LIMIT 1`, envKey, version)
	if err != nil {
		return model.Deployment{}, err
	}
	d, err := pgx.CollectExactlyOneRow(rows, func(r pgx.CollectableRow) (model.Deployment, error) {
		var d model.Deployment
		var snap []byte
		err := r.Scan(&d.ID, &d.EnvironmentKey, &d.Version, &d.Comment, &d.Actor, &d.Status, &d.RollbackOf,
			&d.CreatedAt, &d.ConfirmedAt, &d.FlagCount, &snap)
		if err != nil {
			return d, err
		}
		return d, json.Unmarshal(snap, &d.Snapshot)
	})
	return d, mapErr(err)
}

// DeployRequest describes a deployment. Build receives the previous snapshot
// (nil for the first deployment) and the new version number, and returns the
// snapshot to publish.
type DeployRequest struct {
	EnvironmentKey string
	Actor          string
	Comment        string
	RollbackOf     *int
	Build          func(prev model.Snapshot, version int) (model.Snapshot, error)
}

// Deploy records a deployment and atomically replaces the environment's rows
// in goff_flags, which the GOFF relay proxy polls.
func (s *Store) Deploy(ctx context.Context, req DeployRequest) (model.Deployment, error) {
	var out model.Deployment
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var envID int64
		// Lock the environment so concurrent deploys get sequential versions.
		if err := tx.QueryRow(ctx, `SELECT id FROM environments WHERE key = $1 FOR UPDATE`, req.EnvironmentKey).Scan(&envID); err != nil {
			return err
		}
		var prev model.Snapshot
		var lastVersion int
		latest, err := getDeployment(ctx, tx, req.EnvironmentKey, 0)
		switch {
		case err == nil:
			prev, lastVersion = latest.Snapshot, latest.Version
		case err != ErrNotFound:
			return err
		}
		version := lastVersion + 1
		snap, err := req.Build(prev, version)
		if err != nil {
			return err
		}

		if err := tx.QueryRow(ctx, `INSERT INTO deployments (environment_id, version, comment, actor, rollback_of, snapshot)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at`,
			envID, version, req.Comment, req.Actor, req.RollbackOf, mustJSON(snap)).Scan(&out.ID, &out.CreatedAt); err != nil {
			return err
		}
		if err := publish(ctx, tx, req.EnvironmentKey, snap); err != nil {
			return err
		}

		out.EnvironmentKey = req.EnvironmentKey
		out.Version = version
		out.Comment = req.Comment
		out.Actor = req.Actor
		out.Status = model.DeploymentPublished
		out.RollbackOf = req.RollbackOf
		out.FlagCount = len(snap)
		action := "environment.deployed"
		if req.RollbackOf != nil {
			action = "environment.rolled_back"
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: req.Actor, Action: action, EntityType: "environment",
			EntityKey: req.EnvironmentKey, EnvironmentKey: req.EnvironmentKey,
			Details: mustJSON(map[string]any{"version": version, "comment": req.Comment, "rollbackOf": req.RollbackOf, "flags": len(snap)})})
	})
	return out, mapErr(err)
}

// publish replaces the environment's rows in goff_flags: every flag goes to
// the server flag set, flags available to client-side SDKs also go to the
// client flag set.
func publish(ctx context.Context, tx pgx.Tx, envKey string, snap model.Snapshot) error {
	server := model.FlagSetName(envKey, model.APIKeyServer)
	client := model.FlagSetName(envKey, model.APIKeyClient)
	if _, err := tx.Exec(ctx, `DELETE FROM goff_flags WHERE flagset = ANY($1)`, []string{server, client}); err != nil {
		return err
	}
	rows := make([][]any, 0, len(snap))
	for key, cfg := range snap {
		rows = append(rows, []any{key, server, []byte(cfg)})
		if compiler.IsClientSide(cfg) {
			rows = append(rows, []any{key, client, []byte(cfg)})
		}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"goff_flags"}, []string{"flag_name", "flagset", "config"}, pgx.CopyFromRows(rows))
	return err
}

// ConfirmDeployments marks all published deployments of an environment as
// picked up by the relay proxy. Returns the versions confirmed.
func (s *Store) ConfirmDeployments(ctx context.Context, envKey string, at time.Time) ([]int, error) {
	rows, err := s.pool.Query(ctx, `UPDATE deployments d SET status = 'confirmed', confirmed_at = $2
		FROM environments e WHERE e.id = d.environment_id AND e.key = $1 AND d.status = 'published' AND d.created_at <= $2
		RETURNING d.version`, envKey, at)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}
