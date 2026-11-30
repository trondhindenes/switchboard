import type { FlagType, Variation } from '../api'
import { variationColor } from './ui'

/** Variation being edited; the value is kept as text until saved. */
export interface VariationDraft {
  name: string
  text: string
  description: string
}

export function toDrafts(vars: Variation[], type: FlagType): VariationDraft[] {
  return vars.map((v) => ({
    name: v.name,
    text: type === 'string' ? String(v.value) : type === 'json' ? JSON.stringify(v.value, null, 2) : JSON.stringify(v.value),
    description: v.description ?? '',
  }))
}

export function defaultDrafts(type: FlagType): VariationDraft[] {
  switch (type) {
    case 'boolean':
      return [
        { name: 'on', text: 'true', description: '' },
        { name: 'off', text: 'false', description: '' },
      ]
    case 'string':
      return [
        { name: 'treatment', text: 'treatment', description: '' },
        { name: 'control', text: 'control', description: '' },
      ]
    case 'number':
      return [
        { name: 'high', text: '100', description: '' },
        { name: 'low', text: '10', description: '' },
      ]
    case 'json':
      return [
        { name: 'enabled', text: '{\n  "enabled": true\n}', description: '' },
        { name: 'disabled', text: '{\n  "enabled": false\n}', description: '' },
      ]
  }
}

export function fromDrafts(drafts: VariationDraft[], type: FlagType): Variation[] {
  return drafts.map((d) => {
    let value: unknown
    switch (type) {
      case 'string':
        value = d.text
        break
      case 'boolean':
        value = d.text === 'true'
        break
      case 'number':
        value = Number(d.text)
        if (d.text.trim() === '' || Number.isNaN(value)) throw new Error(`Variation "${d.name}": not a number`)
        break
      case 'json':
        try {
          value = JSON.parse(d.text)
        } catch {
          throw new Error(`Variation "${d.name}": invalid JSON`)
        }
        if (typeof value !== 'object' || value === null) throw new Error(`Variation "${d.name}": must be a JSON object or array`)
        break
    }
    return { name: d.name.trim(), value, ...(d.description ? { description: d.description } : {}) }
  })
}

export function VariationsEditor({ type, drafts, onChange }: { type: FlagType; drafts: VariationDraft[]; onChange: (d: VariationDraft[]) => void }) {
  const names = drafts.map((d) => d.name)
  const set = (i: number, patch: Partial<VariationDraft>) => onChange(drafts.map((d, j) => (j === i ? { ...d, ...patch } : d)))
  return (
    <div className="stack" style={{ gap: 8 }}>
      {drafts.map((d, i) => (
        <div key={i} className="row" style={{ alignItems: 'flex-start', flexWrap: 'nowrap' }}>
          <span className="var-swatch" style={{ background: variationColor(names, d.name), marginTop: 11 }} />
          <input className="input-mono" style={{ width: 150 }} placeholder="name" value={d.name} onChange={(e) => set(i, { name: e.target.value })} />
          {type === 'boolean' ? (
            <select style={{ width: 120 }} value={d.text} onChange={(e) => set(i, { text: e.target.value })}>
              <option value="true">true</option>
              <option value="false">false</option>
            </select>
          ) : type === 'json' ? (
            <textarea className="input-mono grow" rows={3} value={d.text} onChange={(e) => set(i, { text: e.target.value })} />
          ) : (
            <input
              className="grow"
              type={type === 'number' ? 'number' : 'text'}
              placeholder="value"
              value={d.text}
              onChange={(e) => set(i, { text: e.target.value })}
            />
          )}
          <input className="grow" placeholder="description (optional)" value={d.description} onChange={(e) => set(i, { description: e.target.value })} />
          <button className="icon-btn" style={{ marginTop: 3 }} disabled={drafts.length <= 1} onClick={() => onChange(drafts.filter((_, j) => j !== i))} aria-label="Remove variation">✕</button>
        </div>
      ))}
      <div>
        <button
          className="btn btn-sm"
          onClick={() =>
            onChange([...drafts, { name: `variation-${drafts.length + 1}`, text: type === 'boolean' ? 'true' : type === 'json' ? '{}' : '', description: '' }])
          }
        >
          + Variation
        </button>
      </div>
    </div>
  )
}
