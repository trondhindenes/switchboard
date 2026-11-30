import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type ContextAttribute } from '../api'
import { ErrorBanner, Loading, Modal, useEnv } from '../components/ui'
import { ApiKeysCard } from './ApiKeysCard'

export function SettingsPage() {
  return (
    <div className="stack-lg">
      <div className="page-header">
        <div>
          <h1>Settings</h1>
          <p className="sub">Environments, API keys, context attributes and the relay proxy setup.</p>
        </div>
      </div>
      <EnvironmentsCard />
      <ApiKeysCard />
      <AttributesCard />
      <RelayConfigCard />
    </div>
  )
}

function EnvironmentsCard() {
  const qc = useQueryClient()
  const { environments } = useEnv()
  const [adding, setAdding] = useState(false)
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [removing, setRemoving] = useState<string | null>(null)
  const done = () => {
    qc.invalidateQueries({ queryKey: ['environments'] })
    qc.invalidateQueries({ queryKey: ['flags'] })
  }
  const create = useMutation({
    mutationFn: () => api.createEnvironment({ key, name: name || key, sortOrder: environments.length }),
    onSuccess: () => {
      setAdding(false)
      setKey('')
      setName('')
      done()
    },
  })
  const remove = useMutation({
    mutationFn: (k: string) => api.deleteEnvironment(k),
    onSuccess: () => {
      setRemoving(null)
      done()
    },
  })

  return (
    <div className="card">
      <div className="card-header">
        <h2>Environments</h2>
        <button className="btn btn-sm" onClick={() => setAdding(true)}>+ Environment</button>
      </div>
      <table className="table">
        <thead><tr><th>Name</th><th>Key</th><th>GOFF flag sets</th><th>Latest deployment</th><th /></tr></thead>
        <tbody>
          {environments.map((e) => (
            <tr key={e.key}>
              <td style={{ fontWeight: 600 }}>{e.name}</td>
              <td className="mono">{e.key}</td>
              <td className="small">
                <code>{e.key}</code> <span className="faint">server</span> · <code>{e.key}-client</code> <span className="faint">client</span>
              </td>
              <td className="small muted">{e.latestDeployment ? `v${e.latestDeployment.version} (${e.latestDeployment.status})` : 'never'}</td>
              <td style={{ textAlign: 'right' }}>
                <button className="btn btn-sm btn-danger" onClick={() => setRemoving(e.key)}>Delete</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {adding && (
        <div className="card-pad stack" style={{ borderTop: '1px solid var(--border)' }}>
          <div className="row">
            <input placeholder="Name (Staging)" value={name} onChange={(e) => setName(e.target.value)} />
            <input
              className="input-mono"
              placeholder="key (staging)"
              value={key}
              onChange={(e) => setKey(e.target.value.toLowerCase())}
            />
            <button className="btn btn-primary" disabled={!key || create.isPending} onClick={() => create.mutate()}>Create</button>
            <button className="btn" onClick={() => setAdding(false)}>Cancel</button>
          </div>
          <p className="small muted">
            The key names the environment's GOFF flag sets: <code>{key || 'key'}</code> for server-side SDKs and{' '}
            <code>{key || 'key'}-client</code> for client-side SDKs. Create API keys for them below.
          </p>
          <ErrorBanner error={create.error} />
        </div>
      )}
      {removing && (
        <Modal
          title={`Delete ${removing}?`}
          onClose={() => setRemoving(null)}
          footer={
            <>
              <button className="btn" onClick={() => setRemoving(null)}>Cancel</button>
              <button className="btn btn-primary" onClick={() => remove.mutate(removing)} disabled={remove.isPending}>Delete environment</button>
            </>
          }
        >
          <p>
            This deletes the environment's targeting, deployment history and API keys, and removes its published flags: the
            relay proxy flag sets <code>{removing}</code> and <code>{removing}-client</code> stop serving flags.
          </p>
          <ErrorBanner error={remove.error} />
        </Modal>
      )}
    </div>
  )
}

function AttributesCard() {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['attributes'], queryFn: api.attributes })
  const [draft, setDraft] = useState<ContextAttribute>({ name: '', type: 'string', description: '' })
  const done = () => qc.invalidateQueries({ queryKey: ['attributes'] })
  const save = useMutation({
    mutationFn: (a: ContextAttribute) => api.saveAttribute(a),
    onSuccess: () => {
      setDraft({ name: '', type: 'string', description: '' })
      done()
    },
  })
  const del = useMutation({ mutationFn: (n: string) => api.deleteAttribute(n), onSuccess: done })

  return (
    <div className="card">
      <div className="card-header">
        <div>
          <h2>Context attributes</h2>
          <p className="small muted">Attributes your apps send in the evaluation context. The rule builder suggests them and picks the right input.</p>
        </div>
      </div>
      {q.isLoading ? (
        <Loading />
      ) : (
        <table className="table">
          <thead><tr><th>Attribute</th><th>Type</th><th>Description</th><th /></tr></thead>
          <tbody>
            {q.data?.map((a) => (
              <tr key={a.name}>
                <td className="mono">{a.name}</td>
                <td>
                  <select value={a.type} onChange={(e) => save.mutate({ ...a, type: e.target.value as ContextAttribute['type'] })}>
                    <option value="string">string</option>
                    <option value="number">number</option>
                    <option value="boolean">boolean</option>
                    <option value="list">list</option>
                  </select>
                </td>
                <td className="muted">{a.description}</td>
                <td style={{ textAlign: 'right' }}>
                  <button className="icon-btn" onClick={() => del.mutate(a.name)} title="Remove">✕</button>
                </td>
              </tr>
            ))}
            <tr>
              <td><input className="input-mono" placeholder="new attribute" value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} /></td>
              <td>
                <select value={draft.type} onChange={(e) => setDraft({ ...draft, type: e.target.value as ContextAttribute['type'] })}>
                  <option value="string">string</option>
                  <option value="number">number</option>
                  <option value="boolean">boolean</option>
                  <option value="list">list</option>
                </select>
              </td>
              <td><input style={{ width: '100%' }} placeholder="description" value={draft.description} onChange={(e) => setDraft({ ...draft, description: e.target.value })} /></td>
              <td style={{ textAlign: 'right' }}>
                <button className="btn btn-sm" disabled={!draft.name} onClick={() => save.mutate(draft)}>Add</button>
              </td>
            </tr>
          </tbody>
        </table>
      )}
      {(save.error || del.error) && <div className="card-pad"><ErrorBanner error={save.error ?? del.error} /></div>}
    </div>
  )
}

function RelayConfigCard() {
  const q = useQuery({ queryKey: ['relay-config'], queryFn: api.relayConfig })
  const meta = useQuery({ queryKey: ['meta'], queryFn: api.meta })
  const [copied, setCopied] = useState(false)
  return (
    <div className="card">
      <div className="card-header">
        <div>
          <h2>Relay proxy configuration</h2>
          <p className="small muted">
            {meta.data?.relayConfigPath ? (
              <>Written to <code>{meta.data.relayConfigPath}</code> whenever environments or API keys change. Keys and secrets are masked here.</>
            ) : (
              <>A <code>goff-proxy.yml</code> for the relay proxy with two flag sets per environment, wired to this admin system. Set <code>RELAY_CONFIG_PATH</code> to have this service write it.</>
            )}
            {!meta.data?.signedWebhooks && ' Warning: WEBHOOK_SECRET is not set, so ingest endpoints accept unsigned requests.'}
          </p>
        </div>
        <button
          className="btn btn-sm"
          onClick={() => {
            navigator.clipboard.writeText(q.data ?? '').then(() => {
              setCopied(true)
              setTimeout(() => setCopied(false), 1500)
            })
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      <div className="card-pad">{q.isLoading ? <Loading /> : <pre className="code">{q.data}</pre>}</div>
    </div>
  )
}
