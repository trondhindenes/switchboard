import type { Serve, Variation } from '../api'
import { formatValue, variationColor } from './ui'

export function ServeEditor({ serve, variations, onChange }: { serve: Serve; variations: Variation[]; onChange: (s: Serve) => void }) {
  const names = variations.map((v) => v.name)
  const pct = serve.percentages ?? {}
  const sum = names.reduce((acc, n) => acc + (pct[n] ?? 0), 0)

  const switchType = (type: Serve['type']) => {
    if (type === serve.type) return
    if (type === 'variation') {
      onChange({ type, variation: serve.variation ?? names[0] })
    } else {
      // Start with an even split.
      const even = Math.floor((100 / names.length) * 100) / 100
      const p: Record<string, number> = {}
      names.forEach((n, i) => (p[n] = i === names.length - 1 ? Math.round((100 - even * (names.length - 1)) * 100) / 100 : even))
      onChange({ type, percentages: p })
    }
  }

  return (
    <div className="row" style={{ gap: 10, alignItems: 'flex-start' }}>
      <div className="seg">
        <button className={serve.type === 'variation' ? 'active' : ''} onClick={() => switchType('variation')}>Variation</button>
        <button className={serve.type === 'percentage' ? 'active' : ''} onClick={() => switchType('percentage')}>Percentage split</button>
      </div>
      {serve.type === 'variation' ? (
        <div className="row">
          <span className="var-swatch" style={{ background: variationColor(names, serve.variation ?? '') }} />
          <select value={serve.variation ?? ''} onChange={(e) => onChange({ type: 'variation', variation: e.target.value })}>
            {!names.includes(serve.variation ?? '') && <option value={serve.variation}>{serve.variation || 'choose…'}</option>}
            {variations.map((v) => (
              <option key={v.name} value={v.name}>
                {v.name} — {formatValue(v.value)}
              </option>
            ))}
          </select>
        </div>
      ) : (
        <div className="stack" style={{ gap: 6 }}>
          {variations.map((v) => (
            <div className="pct-row" key={v.name}>
              <span className="var-swatch" style={{ background: variationColor(names, v.name) }} />
              <span style={{ width: 120 }} className="mono small">{v.name}</span>
              <input
                type="number"
                min={0}
                max={100}
                step="any"
                value={pct[v.name] ?? 0}
                onChange={(e) => onChange({ type: 'percentage', percentages: { ...pct, [v.name]: Number(e.target.value) } })}
              />
              <span className="faint">%</span>
            </div>
          ))}
          <div className="row small">
            <div className="pct-bar">
              {names.map((n) => (
                <div key={n} style={{ width: `${Math.max(0, pct[n] ?? 0)}%`, background: variationColor(names, n) }} />
              ))}
            </div>
            <span className={Math.abs(sum - 100) < 0.001 ? 'muted' : ''} style={Math.abs(sum - 100) < 0.001 ? undefined : { color: 'var(--danger)', fontWeight: 600 }}>
              Total {Math.round(sum * 100) / 100}%
            </span>
          </div>
        </div>
      )}
    </div>
  )
}
