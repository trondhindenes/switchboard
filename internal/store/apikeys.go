package store

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/trondhindenes/switchboard/internal/model"
	"github.com/trondhindenes/switchboard/internal/relayconfig"
)

const apiKeyColumns = `k.id, e.key, k.name, k.kind, k.key, k.created_by, k.created_at, k.revoked_by, k.revoked_at`

func scanAPIKey(r pgx.CollectableRow) (model.APIKey, error) {
	var k model.APIKey
	err := r.Scan(&k.ID, &k.EnvironmentKey, &k.Name, &k.Kind, &k.Key, &k.CreatedBy, &k.CreatedAt, &k.RevokedBy, &k.RevokedAt)
	return k, err
}

// NewAPIKeyValue returns a random key such as "sb_cli_3kq...". The prefix
// tells people what kind of key they are looking at.
func NewAPIKeyValue(kind model.APIKeyKind) string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	prefix := relayconfig.APIKeyPrefixServer
	if kind == model.APIKeyClient {
		prefix = relayconfig.APIKeyPrefixClient
	}
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// ListAPIKeys returns every key, active ones first. includeRevoked adds revoked keys.
func (s *Store) ListAPIKeys(ctx context.Context, includeRevoked bool) ([]model.APIKey, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+apiKeyColumns+` FROM api_keys k JOIN environments e ON e.id = k.environment_id
		WHERE $1 OR k.revoked_at IS NULL
		ORDER BY k.revoked_at IS NOT NULL, e.sort_order, e.key, k.kind DESC, k.created_at`, includeRevoked)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanAPIKey)
}

// CreateAPIKey stores a key. An empty k.Key generates one.
func (s *Store) CreateAPIKey(ctx context.Context, actor string, k model.APIKey) (model.APIKey, error) {
	if k.Key == "" {
		k.Key = NewAPIKeyValue(k.Kind)
	}
	k.CreatedBy = actor
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO api_keys (environment_id, name, kind, key, created_by)
			SELECT id, $2, $3, $4, $5 FROM environments WHERE key = $1 RETURNING id, created_at`,
			k.EnvironmentKey, k.Name, k.Kind, k.Key, actor).Scan(&k.ID, &k.CreatedAt); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "api_key.created", EntityType: "api_key",
			EntityKey: k.Name, EnvironmentKey: k.EnvironmentKey,
			Details: mustJSON(map[string]any{"id": k.ID, "kind": k.Kind, "flagSet": model.FlagSetName(k.EnvironmentKey, k.Kind)})})
	})
	return k, mapErr(err)
}

// RevokeAPIKey marks a key revoked. It is removed from the relay proxy config
// at the next sync.
func (s *Store) RevokeAPIKey(ctx context.Context, actor string, id int64) (model.APIKey, error) {
	var k model.APIKey
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE api_keys k SET revoked_at = now(), revoked_by = $2
			FROM environments e WHERE e.id = k.environment_id AND k.id = $1 AND k.revoked_at IS NULL
			RETURNING `+apiKeyColumns, id, actor)
		if err != nil {
			return err
		}
		if k, err = pgx.CollectExactlyOneRow(rows, scanAPIKey); err != nil {
			return err
		}
		return addAudit(ctx, tx, model.AuditEntry{Actor: actor, Action: "api_key.revoked", EntityType: "api_key",
			EntityKey: k.Name, EnvironmentKey: k.EnvironmentKey,
			Details: mustJSON(map[string]any{"id": k.ID, "kind": k.Kind})})
	})
	return k, mapErr(err)
}

// APIKeyExists reports whether a key value was ever stored, revoked or not.
func (s *Store) APIKeyExists(ctx context.Context, key string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM api_keys WHERE key = $1)`, key).Scan(&exists)
	return exists, err
}
