package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type EvaluationEvent struct {
	EnvironmentKey string
	FlagKey        string
	Variation      string
	Value          []byte // JSON
	IsDefault      bool
	Version        string
	UserKey        string
	ContextKind    string
	Source         string
	EvaluatedAt    time.Time
}

func (s *Store) InsertEvents(ctx context.Context, events []EvaluationEvent) (int64, error) {
	rows := make([][]any, 0, len(events))
	for _, e := range events {
		rows = append(rows, []any{e.EnvironmentKey, e.FlagKey, e.Variation, e.Value, e.IsDefault, e.Version,
			e.UserKey, e.ContextKind, e.Source, e.EvaluatedAt})
	}
	return s.pool.CopyFrom(ctx, pgx.Identifier{"evaluation_events"},
		[]string{"environment_key", "flag_key", "variation", "value", "is_default", "version", "user_key", "context_kind", "source", "evaluated_at"},
		pgx.CopyFromRows(rows))
}

func (s *Store) PurgeEvents(ctx context.Context, olderThan time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM evaluation_events WHERE evaluated_at < $1`, olderThan)
	return tag.RowsAffected(), err
}

type SeriesPoint struct {
	Bucket    time.Time `json:"bucket"`
	Variation string    `json:"variation"`
	Count     int64     `json:"count"`
}

type VariationTotal struct {
	Variation string `json:"variation"`
	Count     int64  `json:"count"`
	Users     int64  `json:"users"`
}

type VersionTotal struct {
	Version   string    `json:"version"`
	Count     int64     `json:"count"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

type FlagStats struct {
	Total         int64            `json:"total"`
	Users         int64            `json:"users"`
	DefaultCount  int64            `json:"defaultCount"`
	LastEvaluated *time.Time       `json:"lastEvaluated"`
	Series        []SeriesPoint    `json:"series"`
	Variations    []VariationTotal `json:"variations"`
	Versions      []VersionTotal   `json:"versions"`
}

// bucket must be "hour" or "day" (validated by the caller).
func (s *Store) FlagStats(ctx context.Context, envKey, flagKey string, from time.Time, bucket string) (FlagStats, error) {
	var st FlagStats
	err := s.pool.QueryRow(ctx, `SELECT count(*), count(DISTINCT NULLIF(user_key, '')), count(*) FILTER (WHERE is_default)
		FROM evaluation_events WHERE environment_key = $1 AND flag_key = $2 AND evaluated_at >= $3`,
		envKey, flagKey, from).Scan(&st.Total, &st.Users, &st.DefaultCount)
	if err != nil {
		return st, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT max(evaluated_at) FROM evaluation_events WHERE environment_key = $1 AND flag_key = $2`,
		envKey, flagKey).Scan(&st.LastEvaluated); err != nil {
		return st, err
	}

	rows, err := s.pool.Query(ctx, `SELECT date_trunc($4, evaluated_at) AS b, variation, count(*)
		FROM evaluation_events WHERE environment_key = $1 AND flag_key = $2 AND evaluated_at >= $3
		GROUP BY b, variation ORDER BY b, variation`, envKey, flagKey, from, bucket)
	if err != nil {
		return st, err
	}
	if st.Series, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SeriesPoint]); err != nil {
		return st, err
	}

	rows, err = s.pool.Query(ctx, `SELECT variation, count(*), count(DISTINCT NULLIF(user_key, ''))
		FROM evaluation_events WHERE environment_key = $1 AND flag_key = $2 AND evaluated_at >= $3
		GROUP BY variation ORDER BY count(*) DESC`, envKey, flagKey, from)
	if err != nil {
		return st, err
	}
	if st.Variations, err = pgx.CollectRows(rows, pgx.RowToStructByPos[VariationTotal]); err != nil {
		return st, err
	}

	rows, err = s.pool.Query(ctx, `SELECT version, count(*), min(evaluated_at), max(evaluated_at)
		FROM evaluation_events WHERE environment_key = $1 AND flag_key = $2 AND evaluated_at >= $3
		GROUP BY version ORDER BY max(evaluated_at) DESC`, envKey, flagKey, from)
	if err != nil {
		return st, err
	}
	st.Versions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[VersionTotal])
	return st, err
}

type FlagUsage struct {
	FlagKey       string     `json:"flagKey"`
	Total         int64      `json:"total"`
	Users         int64      `json:"users"`
	DefaultCount  int64      `json:"defaultCount"`
	LastEvaluated *time.Time `json:"lastEvaluated"`
	Variations    int64      `json:"variations"` // distinct variations served in range
}

// Usage summarises evaluations per flag in an environment. Total, Users,
// DefaultCount and Variations cover the range; LastEvaluated is all-time.
func (s *Store) Usage(ctx context.Context, envKey string, from time.Time) ([]FlagUsage, error) {
	rows, err := s.pool.Query(ctx, `
		WITH last AS (
			SELECT flag_key, max(evaluated_at) AS last FROM evaluation_events WHERE environment_key = $1 GROUP BY flag_key
		), ranged AS (
			SELECT flag_key, count(*) AS total, count(DISTINCT NULLIF(user_key, '')) AS users,
				count(*) FILTER (WHERE is_default) AS defaults, count(DISTINCT variation) AS variations
			FROM evaluation_events WHERE environment_key = $1 AND evaluated_at >= $2 GROUP BY flag_key
		)
		SELECT last.flag_key, COALESCE(r.total, 0), COALESCE(r.users, 0), COALESCE(r.defaults, 0), last.last, COALESCE(r.variations, 0)
		FROM last LEFT JOIN ranged r ON r.flag_key = last.flag_key
		ORDER BY last.flag_key`, envKey, from)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[FlagUsage])
}

type TotalPoint struct {
	Bucket time.Time `json:"bucket"`
	Count  int64     `json:"count"`
}

func (s *Store) EnvironmentSeries(ctx context.Context, envKey string, from time.Time, bucket string) ([]TotalPoint, error) {
	rows, err := s.pool.Query(ctx, `SELECT date_trunc($3, evaluated_at) AS b, count(*) FROM evaluation_events
		WHERE environment_key = $1 AND evaluated_at >= $2 GROUP BY b ORDER BY b`, envKey, from, bucket)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[TotalPoint])
}
