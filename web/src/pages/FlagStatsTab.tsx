import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { api, type Flag, type Range } from '../api'
import { Empty, ErrorBanner, Loading, formatDate, formatNumber, timeAgo, useEnv, variationColor } from '../components/ui'

export const ranges: { value: Range; label: string }[] = [
  { value: '1h', label: '1h' },
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
  { value: '30d', label: '30d' },
  { value: '90d', label: '90d' },
]

export function RangePicker({ value, onChange }: { value: Range; onChange: (r: Range) => void }) {
  return (
    <div className="seg">
      {ranges.map((r) => (
        <button key={r.value} className={r.value === value ? 'active' : ''} onClick={() => onChange(r.value)}>
          {r.label}
        </button>
      ))}
    </div>
  )
}

export function formatBucket(iso: string, bucket: string) {
  const d = new Date(iso)
  if (bucket === 'day') return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
  if (bucket === 'minute') return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit' })
}

export function FlagStatsTab({ flag }: { flag: Flag }) {
  const { envKey: env, setEnvKey: setEnv, environments } = useEnv()
  const [range, setRange] = useState<Range>('24h')
  const q = useQuery({
    queryKey: ['flag-stats', flag.key, env, range],
    queryFn: () => api.flagStats(flag.key, env, range),
    refetchInterval: 15_000,
  })
  const names = flag.variations.map((v) => v.name)

  const { rows, series } = useMemo(() => {
    const byBucket = new Map<string, Record<string, number | string>>()
    const seen = new Set<string>()
    for (const p of q.data?.stats.series ?? []) {
      const row = byBucket.get(p.bucket) ?? { bucket: p.bucket }
      row[p.variation] = p.count
      byBucket.set(p.bucket, row)
      seen.add(p.variation)
    }
    const ordered = [...names.filter((n) => seen.has(n)), ...[...seen].filter((n) => !names.includes(n))]
    return { rows: [...byBucket.values()], series: ordered }
  }, [q.data, names])

  const st = q.data?.stats
  const errorRate = st && st.total ? (st.defaultCount / st.total) * 100 : 0

  return (
    <div className="stack-lg">
      <div className="row-between">
        <select value={env} onChange={(e) => setEnv(e.target.value)}>
          {environments.map((e) => (
            <option key={e.key} value={e.key}>{e.name}</option>
          ))}
        </select>
        <RangePicker value={range} onChange={setRange} />
      </div>
      {q.isLoading ? (
        <Loading />
      ) : q.error ? (
        <ErrorBanner error={q.error} />
      ) : st ? (
        <>
          <div className="grid-4">
            <div className="card stat"><div className="label">Evaluations</div><div className="value">{formatNumber(st.total)}</div></div>
            <div className="card stat"><div className="label">Unique users</div><div className="value">{formatNumber(st.users)}</div></div>
            <div className="card stat">
              <div className="label">SDK default served</div>
              <div className="value" style={errorRate > 1 ? { color: 'var(--danger)' } : undefined}>
                {errorRate.toFixed(errorRate && errorRate < 1 ? 2 : 0)}%
              </div>
            </div>
            <div className="card stat">
              <div className="label">Last evaluated</div>
              <div className="value" style={{ fontSize: 17, marginTop: 8 }}>{timeAgo(st.lastEvaluated)}</div>
            </div>
          </div>

          <div className="card">
            <div className="card-header"><h3>Evaluations by variation</h3></div>
            <div className="card-pad">
              {rows.length === 0 ? (
                <Empty title="No evaluations in this period">
                  <p className="small">Evaluation events arrive from the relay proxy's webhook exporter.</p>
                </Empty>
              ) : (
                <ResponsiveContainer width="100%" height={280}>
                  <BarChart data={rows} margin={{ top: 4, right: 8, left: 0, bottom: 0 }}>
                    <CartesianGrid stroke="var(--border)" vertical={false} />
                    <XAxis dataKey="bucket" tickFormatter={(v) => formatBucket(v, q.data!.bucket)} stroke="var(--text-3)" fontSize={11} tickLine={false} />
                    <YAxis stroke="var(--text-3)" fontSize={11} tickLine={false} axisLine={false} width={44} />
                    <Tooltip
                      labelFormatter={(v) => formatBucket(String(v), q.data!.bucket)}
                      contentStyle={{ background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }}
                      cursor={{ fill: 'var(--surface-2)' }}
                    />
                    <Legend wrapperStyle={{ fontSize: 12 }} />
                    {series.map((s) => (
                      <Bar key={s} dataKey={s} stackId="v" fill={variationColor(names, s)} maxBarSize={36} />
                    ))}
                  </BarChart>
                </ResponsiveContainer>
              )}
            </div>
          </div>

          <div className="grid-2">
            <div className="card">
              <div className="card-header"><h3>Variations served</h3></div>
              <table className="table">
                <thead><tr><th>Variation</th><th className="num">Evaluations</th><th className="num">Users</th><th className="num">Share</th></tr></thead>
                <tbody>
                  {st.variations.map((v) => (
                    <tr key={v.variation}>
                      <td>
                        <span className="row" style={{ gap: 6 }}>
                          <span className="var-swatch" style={{ background: variationColor(names, v.variation) }} />
                          <span className="mono">{v.variation}</span>
                        </span>
                      </td>
                      <td className="num">{formatNumber(v.count)}</td>
                      <td className="num">{formatNumber(v.users)}</td>
                      <td className="num">{st.total ? ((v.count / st.total) * 100).toFixed(1) : 0}%</td>
                    </tr>
                  ))}
                  {st.variations.length === 0 && <tr><td colSpan={4} className="faint">No data</td></tr>}
                </tbody>
              </table>
            </div>
            <div className="card">
              <div className="card-header"><h3>Flag versions seen</h3></div>
              <table className="table">
                <thead><tr><th>Version</th><th className="num">Evaluations</th><th>Last seen</th></tr></thead>
                <tbody>
                  {st.versions.map((v) => (
                    <tr key={v.version}>
                      <td className="mono">v{v.version || '?'}</td>
                      <td className="num">{formatNumber(v.count)}</td>
                      <td className="small muted" title={formatDate(v.lastSeen)}>{timeAgo(v.lastSeen)}</td>
                    </tr>
                  ))}
                  {st.versions.length === 0 && <tr><td colSpan={3} className="faint">No data</td></tr>}
                </tbody>
              </table>
            </div>
          </div>
        </>
      ) : null}
    </div>
  )
}
