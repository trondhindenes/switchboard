import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type EvalResult, type Flag, type FlagDetail } from '../api'
import { ErrorBanner, Loading, formatValue, useEnv, variationColor } from '../components/ui'
import { VariationsEditor, fromDrafts, toDrafts, type VariationDraft } from '../components/VariationsEditor'
import { ClientSideCheckbox } from '../components/ClientSideCheckbox'
import { TargetingEditor } from './TargetingEditor'
import { FlagStatsTab } from './FlagStatsTab'
import { AuditList } from './AuditPage'

const tabs = [
  { key: 'targeting', label: 'Targeting' },
  { key: 'test', label: 'Test' },
  { key: 'stats', label: 'Evaluations' },
  { key: 'settings', label: 'Settings' },
  { key: 'history', label: 'History' },
]

export function FlagPage() {
  const { key = '', tab = 'targeting' } = useParams()
  const { envKey, setEnvKey, environments } = useEnv()
  const q = useQuery({ queryKey: ['flag', key], queryFn: () => api.flag(key) })

  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <ErrorBanner error={q.error ?? 'Flag not found'} />
  const { flag } = q.data
  const base = `/flags/${encodeURIComponent(key)}`

  return (
    <div>
      <div className="small faint" style={{ marginBottom: 8 }}>
        <Link to="/flags">Flags</Link> /
      </div>
      <div className="page-header">
        <div>
          <div className="row">
            <h1>{flag.name || flag.key}</h1>
            {flag.archived && <span className="badge">archived</span>}
            {flag.clientSide && <span className="badge badge-accent" title="Available to client-side SDKs">client-side</span>}
          </div>
          <div className="row" style={{ marginTop: 6 }}>
            <span className="chip">{flag.key}</span>
            <span className="badge">{flag.type}</span>
            {flag.tags.map((t) => <span key={t} className="badge">{t}</span>)}
          </div>
          {flag.description && <p className="sub">{flag.description}</p>}
        </div>
        <div className="row">
          {environments.map((e) => {
            const s = q.data.status[e.key]
            return (
              <div key={e.key} className="card" style={{ padding: '8px 12px', minWidth: 130 }}>
                <div className="small faint">{e.name}</div>
                <div className="row" style={{ gap: 6, marginTop: 2 }}>
                  <span className={`dot ${s?.enabled ? 'dot-ok' : ''}`} />
                  <b className="small">{s?.enabled ? 'On' : 'Off'}</b>
                  {s?.deployedVersion ? <span className="faint small">v{s.deployedVersion}</span> : <span className="faint small">not deployed</span>}
                  {s?.error ? <span className="badge badge-danger" title={s.error}>invalid</span> : s?.pending && <span className="badge badge-warn">pending</span>}
                </div>
              </div>
            )
          })}
        </div>
      </div>

      <div className="tabs">
        {tabs.map((t) => (
          <Link key={t.key} to={`${base}/${t.key}`} className={`tab ${t.key === tab ? 'active' : ''}`}>
            {t.label}
          </Link>
        ))}
      </div>

      {tab === 'targeting' && envKey && q.data.environments[envKey] && (
        <TargetingEditor detail={q.data} envKey={envKey} onEnvChange={setEnvKey} />
      )}
      {tab === 'test' && <TestTab detail={q.data} />}
      {tab === 'stats' && <FlagStatsTab flag={flag} />}
      {tab === 'settings' && <SettingsTab flag={flag} />}
      {tab === 'history' && <AuditList filter={{ entityType: 'flag', entityKey: flag.key }} />}
    </div>
  )
}

function TestTab({ detail }: { detail: FlagDetail }) {
  const { environments } = useEnv()
  const attributes = useQuery({ queryKey: ['attributes'], queryFn: api.attributes })
  const [text, setText] = useState('')
  const [source, setSource] = useState<'draft' | 'deployed'>('draft')
  const [results, setResults] = useState<Record<string, EvalResult | string>>({})
  const names = detail.flag.variations.map((v) => v.name)

  useEffect(() => {
    if (text || !attributes.data) return
    const ctx: Record<string, unknown> = { targetingKey: 'user-123' }
    for (const a of attributes.data) {
      if (a.name === 'targetingKey') continue
      ctx[a.name] = a.type === 'number' ? 0 : a.type === 'boolean' ? false : a.type === 'list' ? [] : ''
    }
    setText(JSON.stringify(ctx, null, 2))
  }, [attributes.data, text])

  const run = useMutation({
    mutationFn: async () => {
      const context = JSON.parse(text)
      const out: Record<string, EvalResult | string> = {}
      await Promise.all(
        environments.map(async (e) => {
          const r = await api.evaluate({ environment: e.key, source, flagKey: detail.flag.key, context })
          out[e.key] = r.results[0] ?? r.errors[0]?.message ?? (source === 'deployed' ? 'Not deployed' : 'No result')
        }),
      )
      setResults(out)
    },
  })

  return (
    <div className="grid-2" style={{ alignItems: 'start' }}>
      <div className="card">
        <div className="card-header">
          <h3>Evaluation context</h3>
          <div className="seg">
            <button className={source === 'draft' ? 'active' : ''} onClick={() => setSource('draft')}>Saved draft</button>
            <button className={source === 'deployed' ? 'active' : ''} onClick={() => setSource('deployed')}>Deployed</button>
          </div>
        </div>
        <div className="card-pad stack">
          <textarea className="input-mono" rows={14} value={text} onChange={(e) => setText(e.target.value)} />
          <p className="small faint">
            <code>targetingKey</code> is the user key used for percentage bucketing. Evaluated with GO Feature Flag's own engine.
          </p>
          <div><button className="btn btn-primary" onClick={() => run.mutate()} disabled={run.isPending}>Evaluate</button></div>
          {run.error && <ErrorBanner error={run.error instanceof SyntaxError ? 'Context is not valid JSON' : run.error} />}
        </div>
      </div>
      <div className="stack">
        {environments.map((e) => {
          const r = results[e.key]
          return (
            <div key={e.key} className="card card-pad">
              <div className="row-between">
                <h3>{e.name}</h3>
                {r && typeof r !== 'string' && <span className="badge">{r.reason}</span>}
              </div>
              {!r ? (
                <p className="faint small" style={{ marginTop: 6 }}>Run an evaluation to see the result.</p>
              ) : typeof r === 'string' ? (
                <p className="muted small" style={{ marginTop: 6 }}>{r}</p>
              ) : (
                <div className="stack" style={{ gap: 4, marginTop: 8 }}>
                  <div className="row">
                    <span className="var-swatch" style={{ background: variationColor(names, r.variant) }} />
                    <b className="mono">{r.variant}</b>
                    <span className="chip">{formatValue(r.value)}</span>
                  </div>
                  <div className="small muted">
                    {r.reason === 'DISABLED' && 'Flag is off: the SDK default value is returned.'}
                    {r.reason === 'TARGETING_MATCH' && `Matched rule ${r.ruleName ? `"${r.ruleName}"` : `#${(r.ruleIndex ?? 0) + 1}`}.`}
                    {r.reason === 'SPLIT' && `Percentage split${r.ruleName ? ` in rule "${r.ruleName}"` : ''}.`}
                    {r.reason === 'TARGETING_MATCH_SPLIT' && `Matched rule ${r.ruleName ? `"${r.ruleName}"` : `#${(r.ruleIndex ?? 0) + 1}`} and its percentage split.`}
                    {r.reason === 'DEFAULT' && 'No rule matched: default served.'}
                    {r.errorMessage && <span style={{ color: 'var(--danger)' }}>{r.errorCode}: {r.errorMessage}</span>}
                  </div>
                </div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}

function SettingsTab({ flag }: { flag: Flag }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState(flag.name)
  const [description, setDescription] = useState(flag.description)
  const [tags, setTags] = useState(flag.tags.join(', '))
  const [clientSide, setClientSide] = useState(flag.clientSide)
  const [drafts, setDrafts] = useState<VariationDraft[]>(toDrafts(flag.variations, flag.type))
  const [localError, setLocalError] = useState<string | null>(null)

  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ['flag', flag.key] })
    qc.invalidateQueries({ queryKey: ['flags'] })
    qc.invalidateQueries({ queryKey: ['environments'] })
  }
  const save = useMutation({
    mutationFn: (archived: boolean) =>
      api.updateFlag(flag.key, {
        name,
        description,
        tags: tags.split(',').map((t) => t.trim()).filter(Boolean),
        variations: fromDrafts(drafts, flag.type),
        archived,
        clientSide,
      }),
    onSuccess: invalidate,
  })
  const del = useMutation({
    mutationFn: () => api.deleteFlag(flag.key),
    onSuccess: () => {
      invalidate()
      navigate('/flags')
    },
  })

  const submit = (archived: boolean) => {
    setLocalError(null)
    try {
      fromDrafts(drafts, flag.type)
    } catch (e) {
      setLocalError((e as Error).message)
      return
    }
    save.mutate(archived)
  }

  return (
    <div className="stack-lg" style={{ maxWidth: 860 }}>
      <div className="card card-pad stack">
        <h2>Details</h2>
        <div className="grid-2">
          <label className="field">Name<input value={name} onChange={(e) => setName(e.target.value)} /></label>
          <label className="field"><span className="field-label">Tags <span className="hint">Comma separated</span></span><input value={tags} onChange={(e) => setTags(e.target.value)} /></label>
        </div>
        <label className="field">Description<textarea rows={3} value={description} onChange={(e) => setDescription(e.target.value)} /></label>
        <ClientSideCheckbox checked={clientSide} onChange={setClientSide} />
        {clientSide !== flag.clientSide && (
          <p className="small muted">Takes effect in each environment the next time that environment is deployed.</p>
        )}
        <h2 style={{ marginTop: 8 }}>Variations</h2>
        <p className="small muted">
          Renaming or removing a variation that targeting uses makes those environments invalid until their targeting is updated.
        </p>
        <VariationsEditor type={flag.type} drafts={drafts} onChange={setDrafts} />
        {localError && <div className="banner banner-danger">{localError}</div>}
        <ErrorBanner error={save.error} />
        <div><button className="btn btn-primary" onClick={() => submit(flag.archived)} disabled={save.isPending}>Save</button></div>
      </div>

      <div className="card card-pad stack">
        <h2>{flag.archived ? 'Archived flag' : 'Archive'}</h2>
        {flag.archived ? (
          <>
            <p className="muted">
              Archived flags are removed from every environment on its next deployment. Deleting removes the flag and its
              targeting from the admin system permanently (deployment history keeps its snapshots).
            </p>
            <div className="row">
              <button className="btn" onClick={() => submit(false)}>Restore</button>
              <button
                className="btn btn-danger"
                onClick={() => {
                  if (window.confirm(`Delete ${flag.key} permanently?`)) del.mutate()
                }}
              >
                Delete permanently
              </button>
            </div>
            <ErrorBanner error={del.error} />
          </>
        ) : (
          <>
            <p className="muted">
              Archive a flag once it has been removed from code. It is removed from each environment the next time that
              environment is deployed; until then clients keep getting it.
            </p>
            <div><button className="btn btn-danger" onClick={() => submit(true)}>Archive flag</button></div>
          </>
        )}
      </div>
    </div>
  )
}
