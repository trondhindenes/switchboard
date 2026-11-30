import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { api, type Range, type UsageRow } from '../api'
import { Empty, ErrorBanner, Loading, formatNumber, timeAgo, useEnv } from '../components/ui'
import { RangePicker, formatBucket } from './FlagStatsTab'

const STALE_DAYS = 14

export function InsightsPage() {
  const { envKey, environments } = useEnv()
  const [range, setRange] = useState<Range>('7d')
  const q = useQuery({ queryKey: ['usage', envKey, range], queryFn: () => api.usage(envKey, range), enabled: !!envKey, refetchInterval: 30_000 })
  const env = environments.find((e) => e.key === envKey)

  const rows = q.data?.flags ?? []
  const unknown = rows.filter((r) => !r.known)
  const known = rows.filter((r) => r.known && !r.archived)
  const staleCutoff = Date.now() - STALE_DAYS * 86400_000
  const stale = known.filter((r) => {
    const created = r.createdAt ? new Date(r.createdAt).getTime() : 0
    const last = r.lastEvaluated ? new Date(r.lastEvaluated).getTime() : 0
    return created < staleCutoff && last < staleCutoff
  })
  const errors = known.filter((r) => r.defaultCount > 0).sort((a, b) => b.defaultCount / b.total - a.defaultCount / a.total)
  const settled = known.filter((r) => r.total > 0 && r.variations === 1)
  const total = rows.reduce((n, r) => n + r.total, 0)

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>Insights</h1>
          <p className="sub">Flag usage in {env?.name ?? envKey}, from evaluation events exported by the relay proxy.</p>
        </div>
        <RangePicker value={range} onChange={setRange} />
      </div>
      {q.isLoading ? (
        <Loading />
      ) : q.error ? (
        <ErrorBanner error={q.error} />
      ) : (
        <div className="stack-lg">
          <div className="grid-4">
            <div className="card stat"><div className="label">Evaluations</div><div className="value">{formatNumber(total)}</div></div>
            <div className="card stat"><div className="label">Flags evaluated</div><div className="value">{rows.filter((r) => r.total > 0).length}</div></div>
            <div className="card stat">
              <div className="label">Unknown flags requested</div>
              <div className="value" style={unknown.length ? { color: 'var(--danger)' } : undefined}>{unknown.length}</div>
            </div>
            <div className="card stat"><div className="label">Stale flags</div><div className="value">{stale.length}</div></div>
          </div>

          <div className="card">
            <div className="card-header"><h3>Evaluations over time</h3></div>
            <div className="card-pad">
              {q.data?.series.length ? (
                <ResponsiveContainer width="100%" height={200}>
                  <AreaChart data={q.data.series} margin={{ top: 4, right: 8, left: 0, bottom: 0 }}>
                    <CartesianGrid stroke="var(--border)" vertical={false} />
                    <XAxis dataKey="bucket" tickFormatter={(v) => formatBucket(v, q.data!.bucket)} stroke="var(--text-3)" fontSize={11} tickLine={false} />
                    <YAxis stroke="var(--text-3)" fontSize={11} tickLine={false} axisLine={false} width={44} />
                    <Tooltip
                      labelFormatter={(v) => formatBucket(String(v), q.data!.bucket)}
                      contentStyle={{ background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }}
                    />
                    <Area type="monotone" dataKey="count" name="Evaluations" stroke="var(--chart-1)" fill="var(--chart-1)" fillOpacity={0.15} strokeWidth={2} />
                  </AreaChart>
                </ResponsiveContainer>
              ) : (
                <Empty title="No evaluations in this period" />
              )}
            </div>
          </div>

          <div className="grid-2" style={{ alignItems: 'start' }}>
            <InsightTable
              title="Unknown flags"
              hint="Requested by clients but not defined here. Usually a typo, a removed flag still in code, or a flag created only in another environment."
              rows={unknown}
              render={(r) => <span className="mono">{r.flagKey}</span>}
              extra={(r) => `${formatNumber(r.total)} evals · ${timeAgo(r.lastEvaluated)}`}
            />
            <InsightTable
              title="Serving SDK defaults"
              hint="Evaluations that fell back to the default value in code, usually because of errors such as type mismatches or a missing targeting key."
              rows={errors}
              render={(r) => <FlagLink r={r} />}
              extra={(r) => `${((r.defaultCount / r.total) * 100).toFixed(1)}% of ${formatNumber(r.total)}`}
            />
            <InsightTable
              title={`Stale (no evaluations for ${STALE_DAYS} days)`}
              hint="Candidates for removal from code, then archiving."
              rows={stale}
              render={(r) => <FlagLink r={r} />}
              extra={(r) => `last ${timeAgo(r.lastEvaluated)}`}
            />
            <InsightTable
              title="Serving a single variation"
              hint="Every evaluation in this period got the same variation. If the rollout is finished, the flag can probably be removed."
              rows={settled}
              render={(r) => <FlagLink r={r} />}
              extra={(r) => `${formatNumber(r.total)} evals`}
            />
          </div>
        </div>
      )}
    </div>
  )
}

function FlagLink({ r }: { r: UsageRow }) {
  return (
    <Link to={`/flags/${encodeURIComponent(r.flagKey)}/stats`}>
      {r.name || r.flagKey} {r.name && <span className="mono faint small">{r.flagKey}</span>}
    </Link>
  )
}

function InsightTable({
  title, hint, rows, render, extra,
}: { title: string; hint: string; rows: UsageRow[]; render: (r: UsageRow) => React.ReactNode; extra: (r: UsageRow) => string }) {
  return (
    <div className="card">
      <div className="card-header">
        <h3>{title}</h3>
        <span className={`badge ${rows.length ? 'badge-warn' : 'badge-ok'}`}>{rows.length}</span>
      </div>
      <div className="card-pad stack" style={{ gap: 8 }}>
        <p className="small muted">{hint}</p>
        {rows.length === 0 ? (
          <p className="small faint">Nothing here.</p>
        ) : (
          rows.slice(0, 12).map((r) => (
            <div key={r.flagKey} className="row-between small">
              <span>{render(r)}</span>
              <span className="muted">{extra(r)}</span>
            </div>
          ))
        )}
      </div>
    </div>
  )
}
