import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type Change, type Deployment } from '../api'
import { Empty, ErrorBanner, JsonDiff, Loading, Modal, formatDate, timeAgo, useEnv } from '../components/ui'

export function DeployPage() {
  const params = useParams()
  const navigate = useNavigate()
  const { envKey: globalEnv, setEnvKey, environments } = useEnv()
  const env = params.env ?? globalEnv
  const current = environments.find((e) => e.key === env)

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Deployments</h1>
          <p className="sub">
            Deploying writes the environment's flags to the table GO Feature Flag polls. The relay proxy confirms when it has picked
            them up.
          </p>
        </div>
      </div>
      <div className="row" style={{ marginBottom: 20, alignItems: 'stretch' }}>
        {environments.map((e) => (
          <button
            key={e.key}
            className="card card-pad"
            style={{
              textAlign: 'left', cursor: 'pointer', minWidth: 220, font: 'inherit', color: 'inherit',
              outline: e.key === env ? '2px solid var(--accent)' : 'none',
            }}
            onClick={() => {
              setEnvKey(e.key)
              navigate(`/deploy/${e.key}`)
            }}
          >
            <div className="row-between">
              <h3>{e.name}</h3>
              {e.errorCount > 0 ? (
                <span className="badge badge-danger">{e.errorCount} invalid</span>
              ) : e.pendingCount > 0 ? (
                <span className="badge badge-warn">{e.pendingCount} pending</span>
              ) : (
                <span className="badge badge-ok">up to date</span>
              )}
            </div>
            <div className="small muted row" style={{ marginTop: 8, gap: 6 }}>
              {e.latestDeployment ? (
                <>
                  <span className={`dot ${e.latestDeployment.status === 'confirmed' ? 'dot-ok' : 'dot-warn'}`} />
                  v{e.latestDeployment.version} · {timeAgo(e.latestDeployment.createdAt)}
                </>
              ) : (
                'Never deployed'
              )}
            </div>
          </button>
        ))}
      </div>
      {current ? <EnvironmentDeploy envKey={current.key} envName={current.name} /> : <Loading />}
    </div>
  )
}

function EnvironmentDeploy({ envKey, envName }: { envKey: string; envName: string }) {
  const qc = useQueryClient()
  const [comment, setComment] = useState('')
  const [viewing, setViewing] = useState<number | null>(null)
  const [rollbackTo, setRollbackTo] = useState<Deployment | null>(null)

  const pending = useQuery({ queryKey: ['pending', envKey], queryFn: () => api.pending(envKey) })
  const deployments = useQuery({
    queryKey: ['deployments', envKey],
    queryFn: () => api.deployments(envKey),
    // Poll while waiting for the relay proxy to confirm.
    refetchInterval: (q) => (q.state.data?.some((d) => d.status === 'published') ? 2000 : false),
  })

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['pending'] })
    qc.invalidateQueries({ queryKey: ['deployments', envKey] })
    qc.invalidateQueries({ queryKey: ['environments'] })
    qc.invalidateQueries({ queryKey: ['flags'] })
    qc.invalidateQueries({ queryKey: ['flag'] })
  }
  const deploy = useMutation({
    mutationFn: () => api.deploy(envKey, comment),
    onSuccess: () => {
      setComment('')
      refresh()
    },
  })

  // Refresh environment status once the latest deployment is confirmed.
  const latest = deployments.data?.[0]
  useEffect(() => {
    if (latest?.status === 'confirmed') qc.invalidateQueries({ queryKey: ['environments'] })
  }, [latest?.version, latest?.status, qc])

  const changes = pending.data?.changes ?? []
  const errors = pending.data?.errors ?? []

  return (
    <div className="stack-lg">
      <div className="card">
        <div className="card-header">
          <h2>Pending changes in {envName}</h2>
          <span className="small muted">Compared with v{pending.data?.latestVersion || '—'}</span>
        </div>
        <div className="card-pad stack">
          {pending.isLoading && <Loading />}
          {errors.length > 0 && (
            <div className="banner banner-danger">
              These flags don't compile and block deployment:
              <ul style={{ margin: '6px 0 0', paddingLeft: 18 }}>
                {errors.map((e) => (
                  <li key={e.flagKey}>
                    <Link to={`/flags/${encodeURIComponent(e.flagKey)}`}><b>{e.flagKey}</b></Link>: {e.message}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {!pending.isLoading && changes.length === 0 && errors.length === 0 && (
            <Empty title="Nothing to deploy">
              <p className="small">{envName} matches the saved drafts.</p>
            </Empty>
          )}
          {changes.map((c) => <ChangeRow key={c.flagKey} change={c} />)}
          {changes.length > 0 && (
            <div className="row" style={{ marginTop: 6 }}>
              <input className="grow" placeholder="What changed and why (optional)" value={comment} onChange={(e) => setComment(e.target.value)} />
              <button className="btn btn-primary" disabled={deploy.isPending || errors.length > 0} onClick={() => deploy.mutate()}>
                {deploy.isPending ? 'Deploying…' : `Deploy ${changes.length} change${changes.length === 1 ? '' : 's'} to ${envName}`}
              </button>
            </div>
          )}
          <ErrorBanner error={deploy.error} />
        </div>
      </div>

      <div className="card">
        <div className="card-header"><h2>History</h2></div>
        {deployments.isLoading ? (
          <Loading />
        ) : !deployments.data?.length ? (
          <Empty title="No deployments yet" />
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>Version</th>
                <th>Comment</th>
                <th>By</th>
                <th>Deployed</th>
                <th>Relay proxy</th>
                <th className="num">Flags</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {deployments.data.map((d, i) => (
                <tr key={d.id}>
                  <td className="mono">v{d.version}{i === 0 && <span className="badge badge-accent" style={{ marginLeft: 6 }}>current</span>}</td>
                  <td>
                    {d.comment || <span className="faint">—</span>}
                    {d.rollbackOf && <span className="badge" style={{ marginLeft: 6 }}>rollback to v{d.rollbackOf}</span>}
                  </td>
                  <td className="small">{d.actor}</td>
                  <td className="small muted" title={formatDate(d.createdAt)}>{timeAgo(d.createdAt)}</td>
                  <td className="small">
                    {d.status === 'confirmed' ? (
                      <span className="row" style={{ gap: 6 }} title={`Confirmed ${formatDate(d.confirmedAt)}`}>
                        <span className="dot dot-ok" />picked up
                      </span>
                    ) : (
                      <span className="row" style={{ gap: 6 }}><span className="dot dot-warn" />waiting…</span>
                    )}
                  </td>
                  <td className="num">{d.flagCount}</td>
                  <td style={{ textAlign: 'right' }}>
                    <div className="row" style={{ justifyContent: 'flex-end' }}>
                      <button className="btn btn-sm" onClick={() => setViewing(d.version)}>View</button>
                      {/* Hidden on the current version, but still taking space so the View buttons line up. */}
                      <button
                        className="btn btn-sm"
                        style={i === 0 ? { visibility: 'hidden' } : undefined}
                        disabled={i === 0}
                        onClick={() => setRollbackTo(d)}
                      >
                        Roll back
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      {viewing !== null && <DeploymentModal envKey={envKey} version={viewing} onClose={() => setViewing(null)} />}
      {rollbackTo && <RollbackModal envKey={envKey} envName={envName} target={rollbackTo} onClose={() => setRollbackTo(null)} onDone={refresh} />}
    </div>
  )
}

function ChangeRow({ change }: { change: Change }) {
  const [open, setOpen] = useState(false)
  const badge = { added: 'badge-ok', removed: 'badge-danger', changed: 'badge-warn' }[change.kind]
  return (
    <div className="rule">
      <div className="row-between" style={{ padding: '8px 12px', cursor: 'pointer' }} onClick={() => setOpen(!open)}>
        <div className="row">
          <span className={`badge ${badge}`}>{change.kind}</span>
          <Link to={`/flags/${encodeURIComponent(change.flagKey)}`} onClick={(e) => e.stopPropagation()} className="mono">
            {change.flagKey}
          </Link>
        </div>
        <span className="faint small">{open ? 'Hide diff ▲' : 'Show diff ▼'}</span>
      </div>
      {open && (
        <div style={{ padding: '0 12px 12px' }}>
          <JsonDiff before={strip(change.before)} after={strip(change.after)} />
        </div>
      )}
    </div>
  )
}

function strip(v: unknown) {
  if (!v || typeof v !== 'object') return v
  const { version: _v, ...rest } = v as Record<string, unknown>
  return rest
}

function DeploymentModal({ envKey, version, onClose }: { envKey: string; version: number; onClose: () => void }) {
  const q = useQuery({ queryKey: ['deployment', envKey, version], queryFn: () => api.deployment(envKey, version) })
  const [showSnapshot, setShowSnapshot] = useState(false)
  return (
    <Modal title={`${envKey} · v${version}`} onClose={onClose} wide>
      {q.isLoading ? (
        <Loading />
      ) : q.data ? (
        <div className="stack">
          <div className="small muted">
            {q.data.deployment.comment || 'No comment'} — {q.data.deployment.actor}, {formatDate(q.data.deployment.createdAt)}
          </div>
          <h3>Changes in this deployment</h3>
          {q.data.changes.length === 0 && <p className="faint small">No flag changes (identical to the previous version).</p>}
          {q.data.changes.map((c) => <ChangeRow key={c.flagKey} change={c} />)}
          <div>
            <button className="btn btn-sm" onClick={() => setShowSnapshot(!showSnapshot)}>
              {showSnapshot ? 'Hide' : 'Show'} full snapshot ({q.data.deployment.flagCount} flags)
            </button>
          </div>
          {showSnapshot && <pre className="code">{JSON.stringify(q.data.deployment.snapshot, null, 2)}</pre>}
        </div>
      ) : (
        <ErrorBanner error={q.error} />
      )}
    </Modal>
  )
}

function RollbackModal({
  envKey, envName, target, onClose, onDone,
}: { envKey: string; envName: string; target: Deployment; onClose: () => void; onDone: () => void }) {
  const [comment, setComment] = useState('')
  const m = useMutation({
    mutationFn: () => api.rollback(envKey, target.version, comment),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  return (
    <Modal
      title={`Roll back ${envName} to v${target.version}?`}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn btn-primary" disabled={m.isPending} onClick={() => m.mutate()}>Roll back</button>
        </>
      }
    >
      <div className="stack">
        <p>
          This publishes the exact configuration of v{target.version} as a new deployment. Your saved drafts are not changed, so
          they will show as pending until you edit them or deploy again.
        </p>
        <label className="field">
          Reason
          <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder={`Rollback to version ${target.version}`} />
        </label>
        <ErrorBanner error={m.error} />
      </div>
    </Modal>
  )
}
