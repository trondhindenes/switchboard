import { OpenFeature, ProviderEvents, type Client, type EvaluationContext, type EvaluationDetails, type JsonValue } from '@openfeature/web-sdk'
import { GoFeatureFlagWebProvider } from '@openfeature/go-feature-flag-web-provider'
import { contextPresets, environments, extraFlags, type FlagType } from './config'
import { playground } from './playground'
import { esc } from './util'
import './style.css'

type FlagRef = { key: string; type: FlagType; name?: string; clientSide?: boolean }

const store = {
  get<T>(k: string, fallback: T): T {
    try {
      const v = localStorage.getItem(`testapp.${k}`)
      return v ? (JSON.parse(v) as T) : fallback
    } catch {
      return fallback
    }
  },
  set(k: string, v: unknown) {
    try {
      localStorage.setItem(`testapp.${k}`, JSON.stringify(v))
    } catch {
      /* ignore */
    }
  },
}

let envKey = store.get('env', Object.keys(environments)[0])
if (!environments[envKey]) envKey = Object.keys(environments)[0]
let context: EvaluationContext = store.get('context', Object.values(contextPresets)[0])
let flags: FlagRef[] = []
let status = 'connecting'
const client: Client = OpenFeature.getClient('testapp')

document.querySelector<HTMLDivElement>('#app')!.innerHTML = `
  <header>
    <h1>Flag test app</h1>
    <span id="status" class="pill"></span>
    <select id="env">${Object.entries(environments)
      .map(([k, e]) => `<option value="${esc(k)}">${esc(e.name)}</option>`)
      .join('')}</select>
  </header>
  <main>
    <section class="card">
      <h2>Evaluation context</h2>
      <div class="presets">
        ${Object.keys(contextPresets).map((n) => `<button data-preset="${esc(n)}">${esc(n)}</button>`).join('')}
        <button id="random">Random user</button>
      </div>
      <textarea id="ctx" spellcheck="false" rows="9"></textarea>
      <div class="row"><button id="apply" class="primary">Apply context</button><span id="ctx-error" class="error"></span></div>
    </section>
    <section class="card">
      <h2>Playground <span class="muted">src/playground.ts</span></h2>
      <div id="playground"></div>
    </section>
    <section class="card wide">
      <div class="row-between">
        <h2>Flags</h2>
        <button id="refresh">Re-evaluate</button>
      </div>
      <table>
        <thead><tr><th>Flag</th><th>Value</th><th>Variant</th><th>Reason</th></tr></thead>
        <tbody id="flags"></tbody>
      </table>
    </section>
    <section class="card wide">
      <h2>Provider events</h2>
      <ol id="log"></ol>
    </section>
  </main>
`

const $ = <T extends HTMLElement>(sel: string) => document.querySelector<T>(sel)!
const envSelect = $<HTMLSelectElement>('#env')
const ctxInput = $<HTMLTextAreaElement>('#ctx')
envSelect.value = envKey
ctxInput.value = JSON.stringify(context, null, 2)
if (!context.targetingKey) $('#ctx-error').textContent = 'No targetingKey: GOFF rejects the whole evaluation, so every flag reports FLAG_NOT_FOUND.'

function log(msg: string) {
  const li = document.createElement('li')
  li.innerHTML = `<time>${new Date().toLocaleTimeString()}</time> ${esc(msg)}`
  $('#log').prepend(li)
  while ($('#log').children.length > 50) $('#log').lastElementChild!.remove()
}

function evaluate(f: FlagRef): EvaluationDetails<JsonValue> {
  switch (f.type) {
    case 'boolean':
      return client.getBooleanDetails(f.key, false)
    case 'string':
      return client.getStringDetails(f.key, '')
    case 'number':
      return client.getNumberDetails(f.key, 0)
    default:
      return client.getObjectDetails(f.key, {})
  }
}

// Evaluating sends usage events back through GOFF's data collector, so this only runs when something changed.
function render() {
  const pill = $('#status')
  pill.textContent = status
  pill.className = `pill ${status}`
  $('#flags').innerHTML = flags
    .map((f) => {
      const d = evaluate(f)
      // A flag that is disabled in this environment comes back from GOFF as null, which the provider
      // reports as TYPE_MISMATCH and serves the default value passed to get*Details().
      const err = d.errorCode ? `<span class="error">${esc(d.errorCode)}</span> ` : ''
      // Client keys only get flags marked client-side in the admin; the rest are "not found".
      const serverOnly = environments[envKey].kind === 'client' && f.clientSide === false
      return `<tr class="${d.errorCode ? 'is-error' : ''}">
        <td><div class="mono">${esc(f.key)}</div>${f.name ? `<div class="muted small">${esc(f.name)}</div>` : ''}</td>
        <td class="mono value">${esc(JSON.stringify(d.value))}${d.errorCode ? ' <span class="muted small">(SDK default)</span>' : ''}</td>
        <td class="mono">${esc(d.variant ?? '')}</td>
        <td>${err}${esc(d.reason ?? '')}${serverOnly ? '<div class="muted small">server-only flag: not available to client keys</div>' : ''}</td>
      </tr>`
    })
    .join('')
  try {
    playground(client, $('#playground'))
  } catch (e) {
    $('#playground').innerHTML = `<pre class="error">${esc(e instanceof Error ? e.stack : e)}</pre>`
  }
}

async function loadFlags() {
  let fromAdmin: FlagRef[] = []
  try {
    const res = await fetch('/api/flags')
    if (!res.ok) throw new Error(`${res.status} ${res.statusText}`)
    fromAdmin = ((await res.json()) as FlagRef[]).map(({ key, type, name, clientSide }) => ({ key, type, name, clientSide }))
  } catch (e) {
    log(`could not list flags from the admin API (${e}); only evaluating extraFlags`)
  }
  flags = [...fromAdmin, ...extraFlags.filter((x) => !fromAdmin.some((f) => f.key === x.key))]
}

async function connect() {
  status = 'connecting'
  render()
  const provider = new GoFeatureFlagWebProvider({
    endpoint: `${location.origin}/relay`,
    apiKey: environments[envKey].apiKey,
    dataFlushInterval: 5_000, // send usage events every 5s so the admin stats update quickly
    pollingIntervalMs: 10_000, // fall back to polling if the websocket can't connect
  })
  log(`connecting to flag set "${envKey}"`)
  try {
    await OpenFeature.setProviderAndWait(provider)
  } catch (e) {
    status = 'error'
    log(`provider failed to start: ${e}`)
  }
  render()
}

client.addHandler(ProviderEvents.Ready, () => {
  status = 'ready'
  log('ready')
  render()
})
client.addHandler(ProviderEvents.ConfigurationChanged, (d) => {
  log(`configuration changed${d?.flagsChanged?.length ? `: ${d.flagsChanged.join(', ')}` : ''}`)
  loadFlags().then(render)
})
client.addHandler(ProviderEvents.ContextChanged, () => {
  log('context changed, flags re-fetched')
  render()
})
client.addHandler(ProviderEvents.Stale, () => {
  status = 'stale'
  log('stale')
  render()
})
client.addHandler(ProviderEvents.Error, (d) => {
  status = 'error'
  log(`error: ${d?.message ?? 'unknown'}`)
  render()
})

async function applyContext(next: EvaluationContext) {
  context = next
  store.set('context', context)
  ctxInput.value = JSON.stringify(context, null, 2)
  $('#ctx-error').textContent = context.targetingKey
    ? ''
    : 'No targetingKey: GOFF rejects the whole evaluation, so every flag reports FLAG_NOT_FOUND.'
  await OpenFeature.setContext(context)
}

$('#apply').addEventListener('click', () => {
  try {
    applyContext(JSON.parse(ctxInput.value))
  } catch (e) {
    $('#ctx-error').textContent = String(e)
  }
})
document.querySelectorAll<HTMLButtonElement>('[data-preset]').forEach((b) =>
  b.addEventListener('click', () => applyContext(contextPresets[b.dataset.preset!])),
)
$('#random').addEventListener('click', () => {
  const n = Math.floor(Math.random() * 10_000)
  const pick = <T,>(xs: T[]) => xs[Math.floor(Math.random() * xs.length)]
  applyContext({
    targetingKey: `user-${n}`,
    email: `user${n}@${pick(['example.com', 'example.com', 'acme.com'])}`,
    country: pick(['NO', 'SE', 'DK', 'DE', 'US']),
    plan: pick(['free', 'pro', 'team']),
  })
})
$('#refresh').addEventListener('click', () => loadFlags().then(render))
envSelect.addEventListener('change', () => {
  envKey = envSelect.value
  store.set('env', envKey)
  connect()
})

await OpenFeature.setContext(context)
await loadFlags()
await connect()
