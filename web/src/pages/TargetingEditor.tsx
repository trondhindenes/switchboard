import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type Flag, type FlagDetail, type FlagEnvironment, type Rule } from '../api'
import { ConditionEditor } from '../components/ConditionEditor'
import { ServeEditor } from '../components/ServeEditor'
import { ErrorBanner, JsonDiff, Toggle, newId, useEnv } from '../components/ui'

type Draft = Pick<FlagEnvironment, 'enabled' | 'trackEvents' | 'rules' | 'defaultServe'>

function toDraft(fe: FlagEnvironment): Draft {
  return {
    enabled: fe.enabled,
    trackEvents: fe.trackEvents,
    rules: fe.rules.map((r) => ({ ...r, id: r.id || newId(), conditions: r.conditions ?? [] })),
    defaultServe: fe.defaultServe,
  }
}

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

export function TargetingEditor({ detail, envKey, onEnvChange }: { detail: FlagDetail; envKey: string; onEnvChange: (k: string) => void }) {
  const { environments } = useEnv()
  const qc = useQueryClient()
  const flag = detail.flag
  const saved = detail.environments[envKey]
  const [draft, setDraft] = useState<Draft>(() => toDraft(saved))
  const [showConfig, setShowConfig] = useState(false)

  // Reset the draft when switching environment or after a save reloads data.
  const savedJSON = JSON.stringify(toDraft(saved))
  useEffect(() => {
    setDraft(JSON.parse(savedJSON))
  }, [envKey, savedJSON])

  const dirty = JSON.stringify(stripIds(draft)) !== JSON.stringify(stripIds(JSON.parse(savedJSON)))

  const meta = useQuery({ queryKey: ['meta'], queryFn: api.meta })
  const attributes = useQuery({ queryKey: ['attributes'], queryFn: api.attributes })
  const segments = useQuery({ queryKey: ['segments'], queryFn: api.segments })

  const debounced = useDebounced(draft, 350)
  const preview = useQuery({
    queryKey: ['preview', flag.key, envKey, debounced],
    queryFn: () => api.previewTargeting(flag.key, envKey, debounced),
    placeholderData: (prev) => prev,
  })

  const save = useMutation({
    mutationFn: () => api.saveTargeting(flag.key, envKey, draft),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['flag', flag.key] })
      qc.invalidateQueries({ queryKey: ['flags'] })
      qc.invalidateQueries({ queryKey: ['environments'] })
      qc.invalidateQueries({ queryKey: ['pending'] })
    },
  })

  const setRule = (i: number, r: Rule) => setDraft({ ...draft, rules: draft.rules.map((x, j) => (j === i ? r : x)) })
  const moveRule = (i: number, d: -1 | 1) => {
    const rules = [...draft.rules]
    const [r] = rules.splice(i, 1)
    rules.splice(i + d, 0, r)
    setDraft({ ...draft, rules })
  }
  const addRule = () =>
    setDraft({
      ...draft,
      rules: [
        ...draft.rules,
        {
          id: newId(),
          name: '',
          disabled: false,
          mode: 'builder',
          match: 'all',
          conditions: [{ attribute: '', operator: 'eq', value: '' }],
          serve: { type: 'variation', variation: flag.variations[0]?.name },
        },
      ],
    })

  const compiledRules = useMemo(() => {
    const cfg = preview.data?.config as { targeting?: { query?: string }[] } | undefined
    return cfg?.targeting ?? []
  }, [preview.data])

  const status = detail.status[envKey]

  return (
    <div className="stack-lg">
      <div className="row-between">
        <div className="seg" role="tablist">
          {environments.map((e) => (
            <button key={e.key} className={e.key === envKey ? 'active' : ''} onClick={() => onEnvChange(e.key)}>
              {e.name}
              {detail.status[e.key]?.pending && <span className="dot dot-warn" style={{ marginLeft: 6 }} />}
            </button>
          ))}
        </div>
        <CopyFrom detail={detail} envKey={envKey} onCopy={(fe) => setDraft(toDraft(fe))} />
      </div>

      <div className="card card-pad row-between">
        <div className="row" style={{ gap: 12 }}>
          <Toggle checked={draft.enabled} onChange={(enabled) => setDraft({ ...draft, enabled })} label="Enabled" />
          <div>
            <h3>{draft.enabled ? 'Flag is on' : 'Flag is off'}</h3>
            <p className="muted small">
              {draft.enabled
                ? 'Rules below are evaluated top to bottom; the first match wins.'
                : 'Every evaluation returns the default value passed to the SDK in your code.'}
            </p>
          </div>
        </div>
        <label className="check small muted" title="When off, GO Feature Flag does not export evaluation events for this flag">
          <input type="checkbox" checked={draft.trackEvents} onChange={(e) => setDraft({ ...draft, trackEvents: e.target.checked })} />
          Track evaluations
        </label>
      </div>

      <div className="stack" style={{ opacity: draft.enabled ? 1 : 0.65 }}>
        <div className="row-between">
          <h2>Targeting rules</h2>
          <button className="btn btn-sm" onClick={addRule}>+ Add rule</button>
        </div>
        {draft.rules.length === 0 && <div className="faint small">No rules: everyone gets the default below.</div>}
        {draft.rules.map((r, i) => (
          <RuleCard
            key={r.id}
            index={i}
            count={draft.rules.length}
            rule={r}
            flag={flag}
            compiledQuery={compiledRules[i]?.query}
            onChange={(nr) => setRule(i, nr)}
            onMove={(d) => moveRule(i, d)}
            onDelete={() => setDraft({ ...draft, rules: draft.rules.filter((_, j) => j !== i) })}
            attributes={attributes.data ?? []}
            operators={meta.data?.operators ?? []}
            segments={segments.data ?? []}
          />
        ))}

        <div className="rule">
          <div className="rule-head">
            <span className="rule-index">∗</span>
            <h3>Default</h3>
            <span className="muted small">when no rule matches</span>
          </div>
          <div className="rule-body">
            <div className="serve-row plain">
              <span className="serve-label">Serve</span>
              <ServeEditor serve={draft.defaultServe} variations={flag.variations} onChange={(defaultServe) => setDraft({ ...draft, defaultServe })} />
            </div>
          </div>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <div className="row">
            <h3>GO Feature Flag configuration</h3>
            {preview.data &&
              (preview.data.valid ? <span className="badge badge-ok">valid</span> : <span className="badge badge-danger">invalid</span>)}
          </div>
          <button className="btn btn-sm btn-ghost" onClick={() => setShowConfig(!showConfig)}>
            {showConfig ? 'Hide' : 'Show'} diff vs deployed
          </button>
        </div>
        <div className="card-pad stack">
          {preview.data && !preview.data.valid && <div className="banner banner-danger">{preview.data.error}</div>}
          {showConfig && preview.data?.valid && (
            <>
              <p className="small muted">
                {detail.deployed[envKey] ? `Deployed version ${status?.deployedVersion}` : 'Not deployed yet'} → this draft
                (version is assigned on deploy)
              </p>
              <JsonDiff before={withoutVersion(detail.deployed[envKey])} after={preview.data.config} />
            </>
          )}
          {!showConfig && preview.data?.valid && <p className="small muted">This draft compiles to a valid GOFF flag.</p>}
        </div>
      </div>

      <div className="card sticky-actions">
        <button className="btn btn-primary" disabled={!dirty || save.isPending || preview.data?.valid === false} onClick={() => save.mutate()}>
          {save.isPending ? 'Saving…' : 'Save draft'}
        </button>
        <button className="btn" disabled={!dirty} onClick={() => setDraft(JSON.parse(savedJSON))}>Discard</button>
        <span className="small muted grow">
          {dirty ? 'Unsaved changes.' : status?.pending ? 'Saved. Not deployed yet.' : 'Saved and deployed.'}
        </span>
        {!dirty && status?.pending && (
          <Link className="btn" to={`/deploy/${envKey}`}>Review &amp; deploy →</Link>
        )}
        {save.error && <ErrorBanner error={save.error} />}
      </div>
    </div>
  )
}

function stripIds(d: Draft) {
  return { ...d, rules: d.rules.map(({ id: _id, ...r }) => r) }
}

function withoutVersion(cfg: unknown) {
  if (!cfg || typeof cfg !== 'object') return cfg
  const { version: _v, ...rest } = cfg as Record<string, unknown>
  return rest
}

function CopyFrom({ detail, envKey, onCopy }: { detail: FlagDetail; envKey: string; onCopy: (fe: FlagEnvironment) => void }) {
  const { environments } = useEnv()
  const others = environments.filter((e) => e.key !== envKey)
  if (!others.length) return null
  return (
    <select
      value=""
      onChange={(e) => {
        const fe = detail.environments[e.target.value]
        if (fe) onCopy(fe)
      }}
    >
      <option value="">Copy targeting from…</option>
      {others.map((e) => (
        <option key={e.key} value={e.key}>
          {e.name}
        </option>
      ))}
    </select>
  )
}

function RuleCard({
  index, count, rule, flag, compiledQuery, onChange, onMove, onDelete, attributes, operators, segments,
}: {
  index: number
  count: number
  rule: Rule
  flag: Flag
  compiledQuery?: string
  onChange: (r: Rule) => void
  onMove: (d: -1 | 1) => void
  onDelete: () => void
  attributes: Parameters<typeof ConditionEditor>[0]['attributes']
  operators: Parameters<typeof ConditionEditor>[0]['operators']
  segments: Parameters<typeof ConditionEditor>[0]['segments']
}) {
  const rawCheck = useQuery({
    queryKey: ['validate-query', rule.rawQuery],
    queryFn: () => api.validateQuery(rule.rawQuery ?? ''),
    enabled: rule.mode === 'raw' && !!rule.rawQuery?.trim(),
  })

  const switchMode = (mode: Rule['mode']) => {
    if (mode === rule.mode) return
    if (mode === 'raw') onChange({ ...rule, mode, rawQuery: rule.rawQuery || compiledQuery || '' })
    else onChange({ ...rule, mode })
  }

  return (
    <div className={`rule ${rule.disabled ? 'disabled' : ''}`}>
      <div className="rule-head">
        <span className="rule-index">{index + 1}</span>
        <input
          style={{ height: 28, width: 220 }}
          placeholder="Rule name (optional)"
          value={rule.name}
          onChange={(e) => onChange({ ...rule, name: e.target.value })}
        />
        <div className="seg" style={{ marginLeft: 8 }}>
          <button className={rule.mode === 'builder' ? 'active' : ''} onClick={() => switchMode('builder')} style={{ height: 26 }}>Builder</button>
          <button className={rule.mode === 'raw' ? 'active' : ''} onClick={() => switchMode('raw')} style={{ height: 26 }}>Query</button>
        </div>
        <span className="grow" />
        <label className="check small muted">
          <input type="checkbox" checked={!rule.disabled} onChange={(e) => onChange({ ...rule, disabled: !e.target.checked })} /> Active
        </label>
        <button className="icon-btn" disabled={index === 0} onClick={() => onMove(-1)} title="Move up">↑</button>
        <button className="icon-btn" disabled={index === count - 1} onClick={() => onMove(1)} title="Move down">↓</button>
        <button className="icon-btn" onClick={onDelete} title="Delete rule">🗑</button>
      </div>
      <div className="rule-body">
        {rule.mode === 'builder' ? (
          <>
            <ConditionEditor
              match={rule.match}
              conditions={rule.conditions}
              onChange={(match, conditions) => onChange({ ...rule, match, conditions })}
              attributes={attributes}
              operators={operators}
              segments={segments}
            />
            {compiledQuery && <div className="query-preview" title="Compiled GOFF query">{compiledQuery}</div>}
          </>
        ) : (
          <div className="stack" style={{ gap: 6 }}>
            <textarea
              className="input-mono"
              rows={2}
              placeholder={'email ew "@acme.com" and country in ["NO", "SE"]'}
              value={rule.rawQuery ?? ''}
              onChange={(e) => onChange({ ...rule, rawQuery: e.target.value })}
            />
            <div className="small">
              {rawCheck.data?.valid === false ? (
                <span style={{ color: 'var(--danger)' }}>{rawCheck.data.error}</span>
              ) : rawCheck.data?.valid ? (
                <span style={{ color: 'var(--ok)' }}>✓ Valid GO Feature Flag query</span>
              ) : (
                <span className="faint">
                  GOFF query syntax (or JSONLogic). Operators: eq ne lt gt le ge co sw ew in pr, combined with and / or / not.
                </span>
              )}
            </div>
          </div>
        )}
        <div className="serve-row">
          <span className="serve-label">Serve</span>
          <ServeEditor serve={rule.serve} variations={flag.variations} onChange={(serve) => onChange({ ...rule, serve })} />
        </div>
      </div>
    </div>
  )
}
