import { useEffect, useId, useState } from 'react'
import type { Condition, ContextAttribute, MatchMode, Operator, OperatorInfo, Segment } from '../api'

interface Props {
  match: MatchMode
  conditions: Condition[]
  onChange: (match: MatchMode, conditions: Condition[]) => void
  attributes: ContextAttribute[]
  operators: OperatorInfo[]
  segments?: Segment[] // omit to disallow segment references (when editing a segment)
}

export function ConditionEditor({ match, conditions, onChange, attributes, operators, segments }: Props) {
  const listId = useId()
  const update = (i: number, c: Condition) => onChange(match, conditions.map((x, j) => (j === i ? c : x)))
  const remove = (i: number) => onChange(match, conditions.filter((_, j) => j !== i))

  return (
    <div className="stack" style={{ gap: 8 }}>
      <datalist id={listId}>
        {attributes.map((a) => (
          <option key={a.name} value={a.name}>
            {a.description}
          </option>
        ))}
      </datalist>
      {conditions.length === 0 && <div className="faint small">No conditions yet. Add one below.</div>}
      {conditions.map((c, i) => (
        <div className="cond-row" key={i}>
          <div className="cond-join">
            {i === 0 ? 'if' : (
              <button
                className="btn btn-ghost btn-sm"
                style={{ padding: '0 4px', textTransform: 'uppercase', fontSize: 11.5 }}
                title="Switch between AND / OR"
                onClick={() => onChange(match === 'all' ? 'any' : 'all', conditions)}
              >
                {match === 'all' ? 'and' : 'or'}
              </button>
            )}
          </div>
          {c.segment !== undefined ? (
            <SegmentCondition c={c} segments={segments ?? []} onChange={(nc) => update(i, nc)} />
          ) : (
            <AttributeCondition
              c={c}
              listId={listId}
              attributes={attributes}
              operators={operators}
              onChange={(nc) => update(i, nc)}
            />
          )}
          <button className="icon-btn" onClick={() => remove(i)} aria-label="Remove condition" title="Remove">✕</button>
        </div>
      ))}
      <div className="row" style={{ paddingLeft: 52 }}>
        <button
          className="btn btn-sm"
          onClick={() => onChange(match, [...conditions, { attribute: '', operator: 'eq', value: '' }])}
        >
          + Condition
        </button>
        {segments && (
          <button
            className="btn btn-sm"
            disabled={segments.length === 0}
            title={segments.length === 0 ? 'Create a segment first' : undefined}
            onClick={() => onChange(match, [...conditions, { segment: segments[0]?.key ?? '' }])}
          >
            + Segment
          </button>
        )}
      </div>
    </div>
  )
}

function SegmentCondition({ c, segments, onChange }: { c: Condition; segments: Segment[]; onChange: (c: Condition) => void }) {
  return (
    <>
      <select value={c.negate ? 'not' : 'in'} onChange={(e) => onChange({ ...c, negate: e.target.value === 'not' })}>
        <option value="in">is in segment</option>
        <option value="not">is not in segment</option>
      </select>
      <select
        style={{ gridColumn: 'span 2' }}
        value={c.segment}
        onChange={(e) => onChange({ ...c, segment: e.target.value })}
      >
        {!segments.some((s) => s.key === c.segment) && <option value={c.segment}>{c.segment || 'choose…'} (missing)</option>}
        {segments.map((s) => (
          <option key={s.key} value={s.key}>
            {s.name || s.key}
          </option>
        ))}
      </select>
    </>
  )
}

function AttributeCondition({
  c, listId, attributes, operators, onChange,
}: {
  c: Condition
  listId: string
  attributes: ContextAttribute[]
  operators: OperatorInfo[]
  onChange: (c: Condition) => void
}) {
  const attr = attributes.find((a) => a.name === c.attribute)
  const op = operators.find((o) => o.value === c.operator) ?? operators[0]

  const setOperator = (value: Operator) => {
    const next = operators.find((o) => o.value === value)!
    let v = c.value
    if (next.input === 'list' && !Array.isArray(v)) v = v === '' || v === undefined ? [] : [v]
    if (next.input !== 'list' && Array.isArray(v)) v = v[0] ?? ''
    if (next.input === 'none') v = undefined
    if (op?.input === 'none' && next.input !== 'none') v = next.input === 'list' ? [] : ''
    onChange({ ...c, operator: value, value: v })
  }

  return (
    <>
      <input
        list={listId}
        className="input-mono"
        placeholder="attribute"
        value={c.attribute ?? ''}
        onChange={(e) => onChange({ ...c, attribute: e.target.value })}
      />
      <select value={c.operator} onChange={(e) => setOperator(e.target.value as Operator)}>
        {operators.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      {op?.input === 'none' ? (
        <span />
      ) : op?.input === 'list' ? (
        <ListInput value={Array.isArray(c.value) ? c.value : []} numeric={attr?.type === 'number'} onChange={(v) => onChange({ ...c, value: v })} />
      ) : (
        <ScalarInput
          value={c.value}
          type={op?.input === 'text' ? 'string' : attr?.type ?? inferType(c.value)}
          onChange={(v) => onChange({ ...c, value: v })}
        />
      )}
    </>
  )
}

function inferType(v: unknown): ContextAttribute['type'] {
  if (typeof v === 'number') return 'number'
  if (typeof v === 'boolean') return 'boolean'
  return 'string'
}

function ScalarInput({ value, type, onChange }: { value: unknown; type: ContextAttribute['type']; onChange: (v: unknown) => void }) {
  if (type === 'boolean') {
    return (
      <select value={String(value === true)} onChange={(e) => onChange(e.target.value === 'true')}>
        <option value="true">true</option>
        <option value="false">false</option>
      </select>
    )
  }
  if (type === 'number') {
    return (
      <input
        type="number"
        value={typeof value === 'number' ? value : ''}
        onChange={(e) => onChange(e.target.value === '' ? '' : Number(e.target.value))}
      />
    )
  }
  return <input placeholder="value" value={value === undefined || value === null ? '' : String(value)} onChange={(e) => onChange(e.target.value)} />
}

/** Comma-separated list; keeps the raw text locally so typing is not disturbed. */
function ListInput({ value, numeric, onChange }: { value: unknown[]; numeric: boolean; onChange: (v: unknown[]) => void }) {
  const [text, setText] = useState(value.map(String).join(', '))
  useEffect(() => {
    const parsed = parse(text)
    if (JSON.stringify(parsed) !== JSON.stringify(value)) setText(value.map(String).join(', '))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [JSON.stringify(value)])

  function parse(t: string): unknown[] {
    return t
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
      .map((s) => (numeric && !Number.isNaN(Number(s)) ? Number(s) : s))
  }
  return (
    <input
      placeholder="value1, value2, …"
      value={text}
      onChange={(e) => {
        setText(e.target.value)
        onChange(parse(e.target.value))
      }}
    />
  )
}
