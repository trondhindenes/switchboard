import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type APIKey, type APIKeyKind } from '../api'
import { ErrorBanner, Loading, Modal, formatDate, timeAgo, useEnv } from '../components/ui'

const kindHelp: Record<APIKeyKind, string> = {
  server: 'Backend services. Sees every flag.',
  client: 'Browsers and mobile apps. Only sees flags available to client-side SDKs. Treat it as public.',
}

export function flagSetName(env: string, kind: APIKeyKind) {
  return kind === 'client' ? `${env}-client` : env
}

// "goff_cli_…wxyz"; keys without the goff_ prefix (bootstrapped ones) become "••••wxyz".
function mask(k: string) {
  if (k.length <= 8) return '•'.repeat(k.length)
  const prefix = k.startsWith('goff_') ? k.slice(0, k.indexOf('_', 5) + 1) : ''
  return prefix ? `${prefix}…${k.slice(-4)}` : `••••${k.slice(-4)}`
}

export function ApiKeysCard() {
  const qc = useQueryClient()
  const { environments, envKey } = useEnv()
  const meta = useQuery({ queryKey: ['meta'], queryFn: api.meta })
  const [showRevoked, setShowRevoked] = useState(false)
  const keys = useQuery({ queryKey: ['api-keys', showRevoked], queryFn: () => api.apiKeys(showRevoked) })
  const [adding, setAdding] = useState(false)
  const [env, setEnv] = useState('')
  const [name, setName] = useState('')
  const [kind, setKind] = useState<APIKeyKind>('server')
  const [created, setCreated] = useState<APIKey | null>(null)
  const [revoking, setRevoking] = useState<APIKey | null>(null)
  const [revealed, setRevealed] = useState<Set<number>>(new Set())

  const done = () => {
    qc.invalidateQueries({ queryKey: ['api-keys'] })
    qc.invalidateQueries({ queryKey: ['relay-config'] })
  }
  const create = useMutation({
    mutationFn: () => api.createAPIKey(env || envKey, { name, kind }),
    onSuccess: (k) => {
      setCreated(k)
      setAdding(false)
      setName('')
      done()
    },
  })
  const revoke = useMutation({
    mutationFn: (id: number) => api.revokeAPIKey(id),
    onSuccess: () => {
      setRevoking(null)
      done()
    },
  })

  const managed = !!meta.data?.relayConfigPath
  const byEnv = environments.map((e) => ({ env: e, keys: (keys.data ?? []).filter((k) => k.environmentKey === e.key) }))

  return (
    <div className="card">
      <div className="card-header">
        <div>
          <h2>API keys</h2>
          <p className="small muted">
            SDKs send a key to the relay proxy, and the key decides which flag set they read.{' '}
            {managed
              ? 'Changes reach the relay proxy within seconds.'
              : 'This service does not write the relay proxy config (RELAY_CONFIG_PATH is not set): copy the configuration below after changing keys.'}
          </p>
        </div>
        <div className="row">
          <label className="check small muted">
            <input type="checkbox" checked={showRevoked} onChange={(e) => setShowRevoked(e.target.checked)} />
            Show revoked
          </label>
          <button className="btn btn-sm" onClick={() => { setAdding(true); setCreated(null) }}>+ API key</button>
        </div>
      </div>

      {created?.key && (
        <div className="card-pad" style={{ borderBottom: '1px solid var(--border)' }}>
          <div className="banner">
            <div className="stack" style={{ gap: 6 }}>
              <b>Created {created.kind} key “{created.name}” for {created.environmentKey}</b>
              <div className="row">
                <code className="mono">{created.key}</code>
                <CopyButton text={created.key} />
              </div>
            </div>
          </div>
        </div>
      )}

      {adding && (
        <div className="card-pad stack" style={{ borderBottom: '1px solid var(--border)' }}>
          <div className="row" style={{ flexWrap: 'wrap' }}>
            <select value={env || envKey} onChange={(e) => setEnv(e.target.value)}>
              {environments.map((e) => <option key={e.key} value={e.key}>{e.name}</option>)}
            </select>
            <div className="seg">
              {(['server', 'client'] as const).map((k) => (
                <button key={k} className={kind === k ? 'active' : ''} onClick={() => setKind(k)}>{k === 'server' ? 'Server' : 'Client'}</button>
              ))}
            </div>
            <input placeholder="Name (web app, billing service)" value={name} onChange={(e) => setName(e.target.value)} style={{ minWidth: 240 }} />
            <button className="btn btn-primary" disabled={!name.trim() || create.isPending} onClick={() => create.mutate()}>Create</button>
            <button className="btn" onClick={() => setAdding(false)}>Cancel</button>
          </div>
          <p className="small muted">
            {kindHelp[kind]} Flag set <code>{flagSetName(env || envKey, kind)}</code>.
          </p>
          <ErrorBanner error={create.error} />
        </div>
      )}

      {keys.isLoading ? (
        <Loading />
      ) : (
        <table className="table" style={{ tableLayout: 'fixed' }}>
          <colgroup>
            <col style={{ width: '20%' }} />
            <col style={{ width: 80 }} />
            <col />
            <col style={{ width: '24%' }} />
            <col style={{ width: 96 }} />
          </colgroup>
          <thead><tr><th>Name</th><th>Type</th><th>Key</th><th>Created</th><th /></tr></thead>
          <tbody>
            {byEnv.map(({ env, keys }) => (
              <EnvRows
                key={env.key}
                envName={env.name}
                keys={keys}
                revealed={revealed}
                onReveal={(id) =>
                  setRevealed((s) => {
                    const next = new Set(s)
                    if (!next.delete(id)) next.add(id)
                    return next
                  })
                }
                onRevoke={setRevoking}
              />
            ))}
          </tbody>
        </table>
      )}
      <ErrorBanner error={keys.error} />

      {revoking && (
        <Modal
          title={`Revoke “${revoking.name}”?`}
          onClose={() => setRevoking(null)}
          footer={
            <>
              <button className="btn" onClick={() => setRevoking(null)}>Cancel</button>
              <button className="btn btn-primary" onClick={() => revoke.mutate(revoking.id)} disabled={revoke.isPending}>Revoke key</button>
            </>
          }
        >
          <p>
            SDKs using this {revoking.kind} key for <b>{revoking.environmentKey}</b> get authentication errors as soon as the relay
            proxy reloads its config, and fall back to their default values. This can't be undone; create a new key instead.
          </p>
          <ErrorBanner error={revoke.error} />
        </Modal>
      )}
    </div>
  )
}

function EnvRows({ envName, keys, revealed, onReveal, onRevoke }: {
  envName: string
  keys: APIKey[]
  revealed: Set<number>
  onReveal: (id: number) => void
  onRevoke: (k: APIKey) => void
}) {
  return (
    <>
      <tr>
        <td colSpan={5} className="small" style={{ background: 'var(--surface-2)', fontWeight: 600 }}>{envName}</td>
      </tr>
      {keys.length === 0 && (
        <tr><td colSpan={5} className="faint small">No keys. SDKs can't read this environment's flags yet.</td></tr>
      )}
      {keys.map((k) => (
        <tr key={k.id} style={k.revokedAt ? { opacity: 0.55 } : undefined}>
          <td style={{ fontWeight: 550 }}>{k.name}</td>
          <td>
            <span className={`badge ${k.kind === 'client' ? 'badge-accent' : ''}`} title={kindHelp[k.kind]}>{k.kind}</span>
          </td>
          <td>
            {k.revokedAt ? (
              <span className="small muted" title={formatDate(k.revokedAt)}>revoked {timeAgo(k.revokedAt)} by {k.revokedBy}</span>
            ) : k.key ? (
              <div className="row" style={{ gap: 6 }}>
                {/* Buttons first, so they don't move when the key is shown. */}
                <button className="btn btn-sm" style={{ width: 50 }} onClick={() => onReveal(k.id)}>{revealed.has(k.id) ? 'Hide' : 'Show'}</button>
                <CopyButton text={k.key} />
                <code className="mono small" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                  {revealed.has(k.id) ? k.key : mask(k.key)}
                </code>
              </div>
            ) : null}
          </td>
          <td className="small muted" title={formatDate(k.createdAt)}>{timeAgo(k.createdAt)} by {k.createdBy}</td>
          <td style={{ textAlign: 'right' }}>
            {!k.revokedAt && <button className="btn btn-sm btn-danger" onClick={() => onRevoke(k)}>Revoke</button>}
          </td>
        </tr>
      ))}
    </>
  )
}

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <button
      className="btn btn-sm"
      style={{ minWidth: 58 }}
      onClick={() =>
        navigator.clipboard.writeText(text).then(() => {
          setCopied(true)
          setTimeout(() => setCopied(false), 1500)
        })
      }
    >
      {copied ? 'Copied' : 'Copy'}
    </button>
  )
}
