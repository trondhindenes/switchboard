# Flag test app

A small browser app for trying flag evaluations against the GOFF relay proxy, the same way a real frontend
would: [OpenFeature web SDK](https://openfeature.dev/docs/reference/technologies/client/web/) with the
[GO Feature Flag web provider](https://www.npmjs.com/package/@openfeature/go-feature-flag-web-provider).

```sh
make up        # from the repo root; the test app is part of the stack: http://localhost:5180
```

The compose service mounts this folder, so edits reload in the browser. Its `node_modules` lives in a
Docker volume (Linux binaries). To run it on the host instead: `docker compose stop testapp && make testapp`.

- **Environment** picks an API key: client or server, development or production. A client key only sees flags
  marked *available to client-side SDKs* in the admin; the others come back `FLAG_NOT_FOUND`, and the table says
  so. The keys in `src/config.ts` are the development keys compose bootstraps.
- **Evaluation context**: pick a preset, generate a random user, or edit the JSON and apply it. The provider
  re-fetches every flag for the new context.
- **Flags** lists every flag the admin knows about, plus `extraFlags`, with value, variant and reason.
- **Playground** runs `src/playground.ts` on every change. Put your own experiments there.
- **Provider events**: ready, context changed and configuration changed. The relay proxy pushes changes
  over a websocket, so after a deploy in the admin UI you see the new values here within a few seconds.

Evaluations are reported back through the relay proxy's data collector, so they show up in the admin's
stats (source `PROVIDER_CACHE`, without a flag version).

Things to edit:

| File | |
|---|---|
| `src/playground.ts` | your scratch area |
| `src/config.ts` | API keys to choose from, context presets, extra flag keys |
| `vite.config.ts` | where the relay proxy (`RELAY_URL`) and admin API (`ADMIN_URL`) are; port `VITE_PORT` |

Notes:
- A flag that is **disabled** in an environment comes back from GOFF as `null`. The web provider reports that as
  `TYPE_MISMATCH` and serves the default value you passed in code. An unknown key gives `FLAG_NOT_FOUND`.
- Every render evaluates all flags, and each evaluation counts as usage in the stats.
