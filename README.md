# Switchboard

Switchboard is an administration system for [GO Feature Flag](https://github.com/thomaspoignant/go-feature-flag) (GOFF).
GOFF's relay proxy stays the thing your apps talk to; this system is the source of truth for the flags.
Here you create flags, set targeting per environment, deploy, roll back and look at evaluation stats.

```
 UI (React) ─► Admin API (Go) ─► Postgres ─┬─ admin model: flags, drafts, deployments, audit, events
                    ▲                      └─ goff_flags  ◄── polls ── GOFF relay proxy ◄── your apps
                    ├──── webhook exporter: evaluation events ─────────────┤
                    └──── webhook notifier: "change picked up" ────────────┘
```

## How it fits together

- **Flags and targeting** are edited as drafts. Each environment has its own targeting for every flag.
- **Deploying an environment** compiles its drafts into GOFF flag configuration, validates it with GOFF's own
  core module, stores an immutable snapshot (the deployment) and replaces that environment's rows in `goff_flags`
  in one transaction.
- **The relay proxy** reads `goff_flags` with its PostgreSQL retriever. Each environment is two GOFF *flag sets*:
  `<env>` with every flag, for server-side SDKs, and `<env>-client` with only the flags marked *available to
  client-side SDKs*, for browsers and mobile apps (whose keys are public). It polls every few seconds and serves
  flags from memory. Load on the database is one small query per poll per flag set.
- **API keys** are managed under Settings → API keys. A *server* key reads `<env>`, a *client* key reads
  `<env>-client`. With `RELAY_CONFIG_PATH` set, this service writes the relay proxy's config file (flag sets,
  keys, retriever, webhooks) and rewrites it when environments or keys change. The relay proxy watches the
  file and applies key changes and new or removed flag sets without a restart. Changing anything else in an
  existing flag set (`PUBLIC_URL`, `WEBHOOK_SECRET`, `GOFF_DATABASE_URI`) needs a relay proxy restart.
- **Deployment confirmation**: the relay proxy's webhook notifier calls `/ingest/{env}/notifications` when it
  loads a change, and the deployment is marked *picked up*.
- **Evaluation stats**: the relay proxy's webhook exporter posts batched evaluation events to
  `/ingest/{env}/events`. Requests are verified with the shared HMAC secret (`X-Hub-Signature-256`).
- **Flag versions**: every flag gets a `version` equal to the deployment that last changed it. Evaluation
  events carry it, so stats show which configuration served each evaluation.
- **Segments** are reusable audiences. GOFF has no segments, so they are expanded into rule queries at deploy
  time.
- **Rollback** republishes an earlier snapshot as a new deployment. Drafts are left alone.

## Running locally

```sh
make up          # Postgres :5432, admin UI/API :8080, relay proxy :1031, flag test app :5180
open http://localhost:8080
make loadgen     # optional: evaluations through the relay proxy so the stats pages have data
```

In compose, the admin service writes the relay proxy config into a shared volume, and the relay proxy waits
for it. Compose bootstraps four development keys (`BOOTSTRAP_API_KEYS`): server keys `dev-api-key` and
`prod-api-key`, client keys `dev-client-key` and `prod-client-key`. Create real keys under Settings → API keys.

Evaluate a flag through the relay proxy (OpenFeature Remote Evaluation Protocol):

```sh
curl -s -H 'Authorization: Bearer prod-api-key' -H 'Content-Type: application/json' \
  -d '{"context":{"targetingKey":"user-1","email":"kari@acme.com"}}' \
  http://localhost:1031/ofrep/v1/evaluate/flags/new-checkout
```

http://localhost:5180 is a small browser app that evaluates flags the way a real frontend would (OpenFeature web SDK + GOFF web provider). Pick an environment and an evaluation context to
see what each flag serves. Its usage events flow back into the stats. Edit `testapp/src/playground.ts` to
try flags in your own code. See [`testapp/README.md`](testapp/README.md).

UI development with hot reload: `make dev-ui` (Vite proxies `/api` to the admin service on :8080).

## Configuration

| Variable | Default | |
|---|---|---|
| `DATABASE_URL` | `postgres://switchboard:switchboard@localhost:5432/switchboard?sslmode=disable` | Admin database (migrations run on start) |
| `LISTEN_ADDR` | `:8080` | |
| `WEBHOOK_SECRET` | *(empty)* | HMAC secret shared with the relay proxy's exporters/notifiers. Empty accepts unsigned requests (logged as a warning). |
| `PUBLIC_URL` | `http://localhost:8080` | How the relay proxy reaches this service; used in the generated relay config |
| `GOFF_DATABASE_URI` | | Read-only connection string for the relay proxy; used in the generated relay config |
| `RELAY_CONFIG_PATH` | | Write the relay proxy config file here and keep it up to date (needs `GOFF_DATABASE_URI`). Mount the same file into the relay proxy and start it with `--config` pointing at it |
| `BOOTSTRAP_API_KEYS` | | `env:server\|client:key,...` keys to add at startup, for development setups with known keys. A key that was ever stored (even revoked) is not added again |
| `TRUST_PROXY_AUTH` | `false` | Take the user from `X-Forwarded-Email` / `X-Forwarded-User` (oauth2-proxy and similar) for the audit log |
| `EVENT_RETENTION_DAYS` | `90` | Raw evaluation events older than this are deleted |
| `LOG_LEVEL` | `info` | `debug` logs every API/ingest request |

The relay proxy should use a role that can only `SELECT` from `goff_flags`
(see [`deploy/postgres/init.sql`](deploy/postgres/init.sql). The migration grants it when the role exists).

## Authentication

There is no built-in login yet. Run it behind an authenticating reverse proxy (for example oauth2-proxy) and set
`TRUST_PROXY_AUTH=true` so the audit log records who did what. Keep `/ingest/*` reachable by the relay
proxy. Those endpoints are protected by the webhook signature, not by the proxy login.

SDKs authenticate to the relay proxy with API keys (Settings → API keys). Use server keys in backend services
and client keys in browsers and mobile apps. Client keys only reach flags marked as available to client-side
SDKs, so a public key never exposes backend-only flags or their targeting rules.

## Layout

```
cmd/switchboard    server entry point
cmd/loadgen        evaluation load generator for local testing
testapp/           browser test app (OpenFeature web SDK) for trying flag evaluations
internal/compiler  admin model → GOFF config, validation and evaluation via GOFF's core module
internal/relayconfig relay proxy config generation and the config file writer
internal/store     Postgres access (pgx), deploy transaction
internal/api       JSON API for the UI
internal/ingest    relay proxy webhooks (events, notifications)
internal/migrations SQL migrations (embedded)
internal/webui     embedded UI build
web/               React + TypeScript UI (Vite)
deploy/            Postgres init for docker compose
```
