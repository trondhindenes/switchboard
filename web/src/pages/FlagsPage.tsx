import { useMemo, useState } from 'react'
import { ClientSideCheckbox } from '../components/ClientSideCheckbox'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type FlagType } from '../api'
import { Empty, ErrorBanner, Loading, Modal, formatNumber, timeAgo, useEnv } from '../components/ui'
import { VariationsEditor, defaultDrafts, fromDrafts, type VariationDraft } from '../components/VariationsEditor'

export function FlagsPage() {
  const navigate = useNavigate()
  const { envKey, environments } = useEnv()
  const [search, setSearch] = useState('')
  const [showArchived, setShowArchived] = useState(false)
  const [creating, setCreating] = useState(false)
  const flags = useQuery({ queryKey: ['flags', showArchived], queryFn: () => api.flags(showArchived) })
  const usage = useQuery({ queryKey: ['usage', envKey, '24h'], queryFn: () => api.usage(envKey, '24h'), enabled: !!envKey })

  const usageByKey = useMemo(() => new Map((usage.data?.flags ?? []).map((u) => [u.flagKey, u])), [usage.data])
  const filtered = (flags.data ?? []).filter((f) => {
    const q = search.trim().toLowerCase()
    if (!q) return true
    return f.key.toLowerCase().includes(q) || f.name.toLowerCase().includes(q) || f.tags.some((t) => t.toLowerCase().includes(q))
  })

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Feature flags</h1>
          <p className="sub">Changes are saved as drafts and go live when you deploy an environment.</p>
        </div>
        <button className="btn btn-primary" onClick={() => setCreating(true)}>New flag</button>
      </div>

      <div className="row" style={{ marginBottom: 12 }}>
        <input placeholder="Search by key, name or tag" value={search} onChange={(e) => setSearch(e.target.value)} style={{ width: 300 }} />
        <label className="check small muted">
          <input type="checkbox" checked={showArchived} onChange={(e) => setShowArchived(e.target.checked)} /> Show archived
        </label>
      </div>

      <div className="card">
        {flags.isLoading ? (
          <Loading />
        ) : flags.error ? (
          <div className="card-pad"><ErrorBanner error={flags.error} /></div>
        ) : filtered.length === 0 ? (
          <Empty title={flags.data?.length ? 'No flags match' : 'No flags yet'}>
            {!flags.data?.length && <p>Create your first flag to start targeting users.</p>}
          </Empty>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Type</th>
                {environments.map((e) => (
                  <th key={e.key}>{e.name}</th>
                ))}
                <th className="num">Evaluations 24h</th>
                <th>Last evaluated</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((f) => {
                const u = usageByKey.get(f.key)
                return (
                  <tr key={f.key} className="clickable" onClick={() => navigate(`/flags/${encodeURIComponent(f.key)}`)}>
                    <td>
                      <div className="row" style={{ gap: 6 }}>
                        <span style={{ fontWeight: 600 }}>{f.name || f.key}</span>
                        {f.archived && <span className="badge">archived</span>}
                        {f.clientSide && <span className="badge badge-accent" title="Available to client-side SDKs">client-side</span>}
                      </div>
                      <div className="row" style={{ gap: 6, marginTop: 2 }}>
                        <span className="mono faint small">{f.key}</span>
                        {f.tags.map((t) => (
                          <span key={t} className="badge">{t}</span>
                        ))}
                      </div>
                    </td>
                    <td className="muted">{f.type}</td>
                    {environments.map((e) => {
                      const s = f.environments[e.key]
                      return (
                        <td key={e.key}>
                          <div className="row" style={{ gap: 6 }}>
                            <span className={`dot ${s?.enabled ? 'dot-ok' : ''}`} />
                            <span className="small">{s?.enabled ? 'On' : 'Off'}</span>
                            {s?.error ? (
                              <span className="badge badge-danger" title={s.error}>invalid</span>
                            ) : s?.pending ? (
                              <span className="badge badge-warn" title="Draft differs from what is deployed">pending</span>
                            ) : null}
                          </div>
                        </td>
                      )
                    })}
                    <td className="num">{u ? formatNumber(u.total) : '—'}</td>
                    <td className="muted small">{timeAgo(u?.lastEvaluated)}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}
      </div>
      {creating && <CreateFlagModal onClose={() => setCreating(false)} />}
    </div>
  )
}

function CreateFlagModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [type, setType] = useState<FlagType>('boolean')
  const [tags, setTags] = useState('')
  const [clientSide, setClientSide] = useState(false)
  const [drafts, setDrafts] = useState<VariationDraft[]>(defaultDrafts('boolean'))
  const [localError, setLocalError] = useState<string | null>(null)

  const create = useMutation({
    mutationFn: () =>
      api.createFlag({
        key: key.trim(),
        name: name.trim(),
        description,
        type,
        variations: fromDrafts(drafts, type),
        tags: tags.split(',').map((t) => t.trim()).filter(Boolean),
        clientSide,
      }),
    onSuccess: (f) => {
      qc.invalidateQueries({ queryKey: ['flags'] })
      qc.invalidateQueries({ queryKey: ['environments'] })
      navigate(`/flags/${encodeURIComponent(f.key)}`)
    },
  })

  const submit = () => {
    setLocalError(null)
    try {
      fromDrafts(drafts, type)
    } catch (e) {
      setLocalError((e as Error).message)
      return
    }
    create.mutate()
  }

  const slug = (s: string) => s.toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '')

  return (
    <Modal
      title="New flag"
      onClose={onClose}
      wide
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn btn-primary" disabled={!key || create.isPending} onClick={submit}>Create flag</button>
        </>
      }
    >
      <div className="stack">
        <div className="grid-2">
          <label className="field">
            Name
            <input
              autoFocus
              value={name}
              onChange={(e) => {
                if (!key || key === slug(name)) setKey(slug(e.target.value))
                setName(e.target.value)
              }}
              placeholder="New checkout"
            />
          </label>
          <label className="field">
            <span className="field-label">Key <span className="hint">Used in code. Cannot be changed later.</span></span>
            <input className="input-mono" value={key} onChange={(e) => setKey(e.target.value)} placeholder="new-checkout" />
          </label>
        </div>
        <label className="field">
          Description
          <textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
        </label>
        <div className="grid-2">
          <label className="field">
            Type
            <select
              value={type}
              onChange={(e) => {
                const t = e.target.value as FlagType
                setType(t)
                setDrafts(defaultDrafts(t))
              }}
            >
              <option value="boolean">Boolean</option>
              <option value="string">String</option>
              <option value="number">Number</option>
              <option value="json">JSON</option>
            </select>
          </label>
          <label className="field">
            <span className="field-label">Tags <span className="hint">Comma separated</span></span>
            <input value={tags} onChange={(e) => setTags(e.target.value)} placeholder="checkout, team-payments" />
          </label>
        </div>
        <ClientSideCheckbox checked={clientSide} onChange={setClientSide} />
        <div className="section-label">
          Variations
          <span className="hint">New flags start disabled in every environment and serve the last variation.</span>
        </div>
        <VariationsEditor type={type} drafts={drafts} onChange={setDrafts} />
        {localError && <div className="banner banner-danger">{localError}</div>}
        <ErrorBanner error={create.error} />
      </div>
    </Modal>
  )
}
