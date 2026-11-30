import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery } from '@tanstack/react-query'
import { api, type AuditEntry } from '../api'
import { Empty, ErrorBanner, Loading, formatDate, timeAgo } from '../components/ui'

const actionLabels: Record<string, string> = {
  'flag.created': 'created flag',
  'flag.updated': 'updated flag',
  'flag.deleted': 'deleted flag',
  'flag.targeting_updated': 'changed targeting of',
  'environment.created': 'created environment',
  'environment.updated': 'updated environment',
  'environment.deleted': 'deleted environment',
  'environment.deployed': 'deployed',
  'environment.rolled_back': 'rolled back',
  'segment.saved': 'saved segment',
  'segment.deleted': 'deleted segment',
  'attribute.saved': 'saved attribute',
  'attribute.deleted': 'deleted attribute',
  'api_key.created': 'created API key',
  'api_key.revoked': 'revoked API key',
}

export function AuditPage() {
  const [entityType, setEntityType] = useState('')
  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Audit log</h1>
          <p className="sub">Every change made in the admin system, newest first.</p>
        </div>
        <select value={entityType} onChange={(e) => setEntityType(e.target.value)}>
          <option value="">All changes</option>
          <option value="flag">Flags</option>
          <option value="environment">Environments &amp; deployments</option>
          <option value="segment">Segments</option>
          <option value="api_key">API keys</option>
          <option value="attribute">Context attributes</option>
        </select>
      </div>
      <AuditList filter={{ entityType }} />
    </div>
  )
}

export function AuditList({ filter }: { filter: { entityType?: string; entityKey?: string } }) {
  const q = useInfiniteQuery({
    queryKey: ['audit', filter],
    queryFn: ({ pageParam }) => api.audit({ ...filter, before: pageParam || undefined, limit: 50 }),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.length === 50 ? last[last.length - 1].id : undefined),
  })
  const entries = q.data?.pages.flat() ?? []
  const [open, setOpen] = useState<number | null>(null)

  if (q.isLoading) return <Loading />
  if (q.error) return <ErrorBanner error={q.error} />
  return (
    <div className="card">
      {entries.length === 0 ? (
        <Empty title="No changes recorded" />
      ) : (
        <table className="table">
          <tbody>
            {entries.map((e) => (
              <AuditRow key={e.id} e={e} open={open === e.id} onToggle={() => setOpen(open === e.id ? null : e.id)} />
            ))}
          </tbody>
        </table>
      )}
      {q.hasNextPage && (
        <div className="card-pad">
          <button className="btn" onClick={() => q.fetchNextPage()} disabled={q.isFetchingNextPage}>Load more</button>
        </div>
      )}
    </div>
  )
}

function entityLink(e: AuditEntry) {
  switch (e.entityType) {
    case 'flag':
      return <Link to={`/flags/${encodeURIComponent(e.entityKey)}`} className="mono">{e.entityKey}</Link>
    case 'environment':
      return <Link to={`/deploy/${e.entityKey}`}>{e.entityKey}</Link>
    case 'segment':
      return <Link to="/segments" className="mono">{e.entityKey}</Link>
    case 'api_key':
      return <Link to="/settings">“{e.entityKey}”</Link>
    default:
      return <span className="mono">{e.entityKey}</span>
  }
}

function AuditRow({ e, open, onToggle }: { e: AuditEntry; open: boolean; onToggle: () => void }) {
  const d = e.details as { version?: number; comment?: string; rollbackOf?: number } | undefined
  return (
    <>
      <tr className="clickable" onClick={onToggle}>
        <td style={{ width: 140 }} className="small muted" title={formatDate(e.at)}>{timeAgo(e.at)}</td>
        <td>
          <b>{e.actor}</b> {actionLabels[e.action] ?? e.action} {entityLink(e)}
          {e.environmentKey && e.entityType !== 'environment' && <span className="badge" style={{ marginLeft: 6 }}>{e.environmentKey}</span>}
          {(e.action === 'environment.deployed' || e.action === 'environment.rolled_back') && d?.version && (
            <span className="muted">
              {' '}as v{d.version}
              {d.rollbackOf ? ` (to v${d.rollbackOf})` : ''}
              {d.comment ? ` — “${d.comment}”` : ''}
            </span>
          )}
        </td>
        <td style={{ width: 30 }} className="faint">{e.details ? (open ? '▲' : '▼') : ''}</td>
      </tr>
      {open && e.details !== undefined && (
        <tr>
          <td colSpan={3}>
            <pre className="code">{JSON.stringify(e.details, null, 2)}</pre>
          </td>
        </tr>
      )}
    </>
  )
}
