// Package store is the Postgres data access layer.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/go-feature-flag-admin/goff-admin/internal/model"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// querier is implemented by both the pool and a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Store) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, fn)
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return ErrConflict
		case "23514":
			return fmt.Errorf("%w: invalid value (%s)", ErrInvalid, pgErr.ConstraintName)
		}
	}
	return err
}

var ErrInvalid = errors.New("invalid")

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// Audit ---------------------------------------------------------------------

func addAudit(ctx context.Context, q querier, e model.AuditEntry) error {
	var env *string
	if e.EnvironmentKey != "" {
		env = &e.EnvironmentKey
	}
	var details []byte
	if len(e.Details) > 0 {
		details = e.Details
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_log (actor, action, entity_type, entity_key, environment_key, details)
		VALUES ($1, $2, $3, $4, $5, $6)`, e.Actor, e.Action, e.EntityType, e.EntityKey, env, details)
	return err
}

func (s *Store) AddAudit(ctx context.Context, e model.AuditEntry) error {
	return addAudit(ctx, s.pool, e)
}

type AuditFilter struct {
	EntityType     string
	EntityKey      string
	EnvironmentKey string
	BeforeID       int64
	Limit          int
}

func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]model.AuditEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, at, actor, action, entity_type, entity_key, COALESCE(environment_key, ''), details
		FROM audit_log
		WHERE ($1 = '' OR entity_type = $1)
		  AND ($2 = '' OR entity_key = $2)
		  AND ($3 = '' OR environment_key = $3)
		  AND ($4 = 0 OR id < $4)
		ORDER BY id DESC
		LIMIT $5`, f.EntityType, f.EntityKey, f.EnvironmentKey, f.BeforeID, f.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (model.AuditEntry, error) {
		var e model.AuditEntry
		var details []byte
		err := r.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.EntityType, &e.EntityKey, &e.EnvironmentKey, &details)
		if len(details) > 0 {
			e.Details = details
		}
		return e, err
	})
}

// Environments ----------------------------------------------------------------

func (s *Store) ListEnvironments(ctx context.Context) ([]model.Environment, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, key, name, sort_order, created_at FROM environments ORDER BY sort_order, key`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanEnvironment)
}

func scanEnvironment(r pgx.CollectableRow) (model.Environment, error) {
	var e model.Environment
	err := r.Scan(&e.ID, &e.Key, &e.Name, &e.SortOrder, &e.CreatedAt)
	return e, err
}

func (s *Store) GetEnvironment(ctx context.Context, key string) (model.Environment, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, key, name, sort_order, created_at FROM environments WHERE key = $1`, key)
	if err != nil {
		return model.Environment{}, err
	}
	e, err := pgx.CollectExactlyOneRow(rows, scanEnvironment)
	return e, mapErr(err)
}

func (s *Store) CreateEnvironment(ctx context.Context, actor string, e model.Environment) (model.Environment, error) {
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO environments (key, name, sort_order) VALUES ($1, $2, $3)
			RETURNING id, created_at`, e.Key, e.Name, e.SortOrder).Scan(&e.ID, &e.CreatedAt); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "environment.created", EntityType: "environment",
			EntityKey: e.Key, Details: mustJSON(e)})
	})
	return e, mapErr(err)
}

func (s *Store) UpdateEnvironment(ctx context.Context, actor string, e model.Environment) error {
	return mapErr(s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE environments SET name = $2, sort_order = $3 WHERE key = $1`, e.Key, e.Name, e.SortOrder)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "environment.updated", EntityType: "environment",
			EntityKey: e.Key, Details: mustJSON(e)})
	}))
}

// DeleteEnvironment removes the environment, its targeting, its deployments
// and its published flags.
func (s *Store) DeleteEnvironment(ctx context.Context, actor, key string) error {
	return mapErr(s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM environments WHERE key = $1`, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM goff_flags WHERE flagset = ANY($1)`,
			[]string{model.FlagSetName(key, model.APIKeyServer), model.FlagSetName(key, model.APIKeyClient)}); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "environment.deleted", EntityType: "environment", EntityKey: key})
	}))
}
