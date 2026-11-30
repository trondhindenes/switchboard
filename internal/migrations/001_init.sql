-- Admin model -----------------------------------------------------------------

CREATE TABLE environments (
    id          BIGSERIAL PRIMARY KEY,
    key         TEXT NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9][a-z0-9-]*$'),
    name        TEXT NOT NULL,
    sort_order  INT  NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE flags (
    id          BIGSERIAL PRIMARY KEY,
    key         TEXT NOT NULL UNIQUE CHECK (key ~ '^[A-Za-z0-9][A-Za-z0-9_.-]*$'),
    name        TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    type        TEXT NOT NULL CHECK (type IN ('boolean', 'string', 'number', 'json')),
    variations  JSONB NOT NULL,
    tags        TEXT[] NOT NULL DEFAULT '{}',
    archived    BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Per-environment targeting. This is the draft; deployments snapshot it.
CREATE TABLE flag_environments (
    flag_id        BIGINT NOT NULL REFERENCES flags (id) ON DELETE CASCADE,
    environment_id BIGINT NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    enabled        BOOLEAN NOT NULL DEFAULT false,
    track_events   BOOLEAN NOT NULL DEFAULT true,
    rules          JSONB NOT NULL DEFAULT '[]',
    default_serve  JSONB NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (flag_id, environment_id)
);

CREATE TABLE segments (
    id          BIGSERIAL PRIMARY KEY,
    key         TEXT NOT NULL UNIQUE CHECK (key ~ '^[A-Za-z0-9][A-Za-z0-9_.-]*$'),
    name        TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    match       TEXT NOT NULL DEFAULT 'all' CHECK (match IN ('all', 'any')),
    conditions  JSONB NOT NULL DEFAULT '[]',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE context_attributes (
    name        TEXT PRIMARY KEY,
    type        TEXT NOT NULL CHECK (type IN ('string', 'number', 'boolean', 'list')),
    description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE deployments (
    id             BIGSERIAL PRIMARY KEY,
    environment_id BIGINT NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    version        INT NOT NULL,
    comment        TEXT NOT NULL DEFAULT '',
    actor          TEXT NOT NULL,
    status         TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('published', 'confirmed')),
    rollback_of    INT,
    snapshot       JSONB NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at   TIMESTAMPTZ,
    UNIQUE (environment_id, version)
);

CREATE TABLE audit_log (
    id              BIGSERIAL PRIMARY KEY,
    at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor           TEXT NOT NULL,
    action          TEXT NOT NULL,
    entity_type     TEXT NOT NULL,
    entity_key      TEXT NOT NULL,
    environment_key TEXT,
    details         JSONB
);
CREATE INDEX audit_log_entity_idx ON audit_log (entity_type, entity_key, at DESC);
CREATE INDEX audit_log_at_idx ON audit_log (at DESC);

-- Evaluation events pushed by the relay proxy's webhook exporter.
CREATE TABLE evaluation_events (
    id              BIGSERIAL PRIMARY KEY,
    environment_key TEXT NOT NULL,
    flag_key        TEXT NOT NULL,
    variation       TEXT NOT NULL,
    value           JSONB,
    is_default      BOOLEAN NOT NULL DEFAULT false,
    version         TEXT NOT NULL DEFAULT '',
    user_key        TEXT NOT NULL DEFAULT '',
    context_kind    TEXT NOT NULL DEFAULT '',
    source          TEXT NOT NULL DEFAULT '',
    evaluated_at    TIMESTAMPTZ NOT NULL,
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX evaluation_events_flag_idx ON evaluation_events (environment_key, flag_key, evaluated_at);
CREATE INDEX evaluation_events_at_idx ON evaluation_events (evaluated_at);

-- Published configuration read by the GOFF PostgreSQL retriever ---------------
-- Only deployments write here. One flag set per environment (flagset = environment key).

CREATE TABLE goff_flags (
    flag_name TEXT  NOT NULL,
    flagset   TEXT  NOT NULL,
    config    JSONB NOT NULL,
    PRIMARY KEY (flagset, flag_name)
);

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'goff_reader') THEN
        GRANT SELECT ON goff_flags TO goff_reader;
    END IF;
END
$$;

-- Seed data -------------------------------------------------------------------

INSERT INTO environments (key, name, sort_order) VALUES
    ('development', 'Development', 0),
    ('production', 'Production', 1);

INSERT INTO context_attributes (name, type, description) VALUES
    ('targetingKey', 'string', 'The unique key of the user or entity being evaluated'),
    ('email', 'string', 'User email address'),
    ('country', 'string', 'ISO country code'),
    ('plan', 'string', 'Subscription plan');
