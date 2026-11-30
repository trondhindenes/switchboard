-- Flags can be made available to client-side SDKs (browsers, mobile apps).
-- Each environment is published to two GOFF flag sets: "<env>" with every
-- flag, used by server-side SDKs, and "<env>-client" with only the flags
-- marked client_side.
ALTER TABLE flags ADD COLUMN client_side BOOLEAN NOT NULL DEFAULT false;

-- API keys for the relay proxy. A key gives access to one flag set: the
-- environment's server flag set (kind 'server') or its client flag set (kind
-- 'client'). The relay proxy needs the keys in plain text in its config file,
-- which this service generates. Revoked keys are kept for the audit trail.
CREATE TABLE api_keys (
    id             BIGSERIAL PRIMARY KEY,
    environment_id BIGINT NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    kind           TEXT NOT NULL CHECK (kind IN ('server', 'client')),
    key            TEXT NOT NULL UNIQUE,
    created_by     TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_by     TEXT,
    revoked_at     TIMESTAMPTZ
);
CREATE INDEX api_keys_environment_idx ON api_keys (environment_id) WHERE revoked_at IS NULL;
