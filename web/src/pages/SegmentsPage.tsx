import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type Condition, type MatchMode, type Segment } from '../api'
import { ConditionEditor } from '../components/ConditionEditor'
import { Empty, ErrorBanner, Loading, Modal, timeAgo } from '../components/ui'

export function SegmentsPage() {
  const q = useQuery({ queryKey: ['segments'], queryFn: api.segments })
  const [editing, setEditing] = useState<Segment | 'new' | null>(null)

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Segments</h1>
          <p className="sub">
            Reusable audiences for targeting rules. GO Feature Flag has no segments, so they are expanded into each rule's query
            when an environment is deployed: changing a segment shows up as pending changes on the flags that use it.
          </p>
        </div>
        <button className="btn btn-primary" onClick={() => setEditing('new')}>New segment</button>
      </div>
      <div className="card">
        {q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title="No segments yet"><p>Create one for audiences you target often, such as staff or beta testers.</p></Empty>
        ) : (
          <table className="table">
            <thead><tr><th>Segment</th><th>Query</th><th>Used by</th><th>Updated</th></tr></thead>
            <tbody>
              {q.data.map((s) => (
                <tr key={s.key} className="clickable" onClick={() => setEditing(s)}>
                  <td>
                    <div style={{ fontWeight: 600 }}>{s.name || s.key}</div>
                    <div className="mono faint small">{s.key}</div>
                    {s.description && <div className="small muted">{s.description}</div>}
                  </td>
                  <td style={{ maxWidth: 420 }}>
                    {s.error ? <span className="badge badge-danger">{s.error}</span> : <div className="query-preview">{s.query}</div>}
                  </td>
                  <td className="small">{s.usedBy?.length ? s.usedBy.join(', ') : <span className="faint">unused</span>}</td>
                  <td className="small muted">{timeAgo(s.updatedAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      {editing && <SegmentModal segment={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </div>
  )
}

function SegmentModal({ segment, onClose }: { segment: Segment | null; onClose: () => void }) {
  const qc = useQueryClient()
  const meta = useQuery({ queryKey: ['meta'], queryFn: api.meta })
  const attributes = useQuery({ queryKey: ['attributes'], queryFn: api.attributes })
  const [key, setKey] = useState(segment?.key ?? '')
  const [name, setName] = useState(segment?.name ?? '')
  const [description, setDescription] = useState(segment?.description ?? '')
  const [match, setMatch] = useState<MatchMode>(segment?.match ?? 'all')
  const [conditions, setConditions] = useState<Condition[]>(
    segment?.conditions ?? [{ attribute: 'email', operator: 'ew', value: '' }],
  )

  const done = () => {
    qc.invalidateQueries({ queryKey: ['segments'] })
    qc.invalidateQueries({ queryKey: ['environments'] })
    qc.invalidateQueries({ queryKey: ['flags'] })
    onClose()
  }
  const save = useMutation({ mutationFn: () => api.saveSegment({ key, name, description, match, conditions }), onSuccess: done })
  const del = useMutation({ mutationFn: () => api.deleteSegment(key), onSuccess: done })

  return (
    <Modal
      title={segment ? `Edit ${segment.name || segment.key}` : 'New segment'}
      onClose={onClose}
      wide
      footer={
        <>
          {segment && (
            <button className="btn btn-danger" style={{ marginRight: 'auto' }} onClick={() => del.mutate()} disabled={del.isPending}>
              Delete
            </button>
          )}
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn btn-primary" disabled={!key || save.isPending} onClick={() => save.mutate()}>Save</button>
        </>
      }
    >
      <div className="stack">
        <div className="grid-2">
          <label className="field">Name<input value={name} onChange={(e) => setName(e.target.value)} placeholder="Staff" /></label>
          <label className="field">
            Key
            <input className="input-mono" value={key} disabled={!!segment} onChange={(e) => setKey(e.target.value)} placeholder="staff" />
          </label>
        </div>
        <label className="field">Description<input value={description} onChange={(e) => setDescription(e.target.value)} /></label>
        <h3>Users match when</h3>
        <ConditionEditor
          match={match}
          conditions={conditions}
          onChange={(m, c) => {
            setMatch(m)
            setConditions(c)
          }}
          attributes={attributes.data ?? []}
          operators={meta.data?.operators ?? []}
        />
        {segment?.usedBy && segment.usedBy.length > 0 && (
          <div className="banner banner-info">Used by {segment.usedBy.join(', ')}. Saving makes those flags pending in their environments.</div>
        )}
        <ErrorBanner error={save.error ?? del.error} />
      </div>
    </Modal>
  )
}
