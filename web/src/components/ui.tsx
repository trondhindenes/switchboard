import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, ApiError, type EnvironmentView, type FlagError } from '../api'

// Selected environment ---------------------------------------------------------

interface EnvContextValue {
  envKey: string
  setEnvKey: (k: string) => void
  environments: EnvironmentView[]
}

const EnvContext = createContext<EnvContextValue>({ envKey: '', setEnvKey: () => {}, environments: [] })

function readStoredEnv(): string {
  try {
    return localStorage.getItem('switchboard.env') ?? ''
  } catch {
    return ''
  }
}

export function EnvProvider({ children }: { children: ReactNode }) {
  const { data } = useQuery({ queryKey: ['environments'], queryFn: api.environments })
  const [envKey, setEnvKeyState] = useState(readStoredEnv)
  const environments = data ?? []

  useEffect(() => {
    if (environments.length && !environments.some((e) => e.key === envKey)) {
      // Default to the last (usually production) environment.
      setEnvKeyState(environments[environments.length - 1].key)
    }
  }, [environments, envKey])

  const setEnvKey = (k: string) => {
    setEnvKeyState(k)
    try {
      localStorage.setItem('switchboard.env', k)
    } catch {
      /* ignore */
    }
  }
  return <EnvContext.Provider value={{ envKey, setEnvKey, environments }}>{children}</EnvContext.Provider>
}

export const useEnv = () => useContext(EnvContext)

export function EnvSelect() {
  const { envKey, setEnvKey, environments } = useEnv()
  return (
    <select value={envKey} onChange={(e) => setEnvKey(e.target.value)} aria-label="Environment">
      {environments.map((e) => (
        <option key={e.key} value={e.key}>
          {e.name}
        </option>
      ))}
    </select>
  )
}

// Primitives ----------------------------------------------------------------------

export function Modal({
  title, onClose, children, footer, wide,
}: { title: ReactNode; onClose: () => void; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={`modal ${wide ? 'modal-wide' : ''}`} role="dialog" aria-modal="true">
        <div className="modal-header">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="Close">✕</button>
        </div>
        <div className="modal-body">{children}</div>
        {footer && <div className="modal-footer">{footer}</div>}
      </div>
    </div>
  )
}

export function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label?: string }) {
  return (
    <label className="toggle" title={label}>
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} aria-label={label} />
      <span />
    </label>
  )
}

export function ErrorBanner({ error }: { error: unknown }) {
  if (!error) return null
  const msg = error instanceof Error ? error.message : String(error)
  const details = error instanceof ApiError ? error.details : undefined
  const flagErrors = Array.isArray(details) ? (details as FlagError[]) : []
  return (
    <div className="banner banner-danger">
      {msg}
      {flagErrors.length > 0 && (
        <ul style={{ margin: '6px 0 0', paddingLeft: 18 }}>
          {flagErrors.map((e) => (
            <li key={e.flagKey}>
              <b>{e.flagKey}</b>: {e.message}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export function Loading() {
  return <div className="faint" style={{ padding: 24 }}>Loading…</div>
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <h3>{title}</h3>
      {children}
    </div>
  )
}

// Formatting ------------------------------------------------------------------------

export function timeAgo(iso?: string | null): string {
  if (!iso) return 'never'
  const s = (Date.now() - new Date(iso).getTime()) / 1000
  if (s < 45) return 'just now'
  if (s < 3600) return `${Math.round(s / 60)} min ago`
  if (s < 86400) return `${Math.round(s / 3600)} h ago`
  if (s < 86400 * 30) return `${Math.round(s / 86400)} d ago`
  return new Date(iso).toLocaleDateString()
}

export function formatDate(iso?: string | null): string {
  if (!iso) return '—'
  return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

export function formatValue(v: unknown): string {
  return typeof v === 'string' ? v : JSON.stringify(v)
}

export function formatNumber(n: number): string {
  return n.toLocaleString()
}

const palette = ['var(--chart-1)', 'var(--chart-2)', 'var(--chart-3)', 'var(--chart-4)', 'var(--chart-5)', 'var(--chart-6)']

/** Stable color for a variation, by its position in the flag's variation list. */
export function variationColor(names: string[], name: string): string {
  const i = names.indexOf(name)
  if (name === 'SdkDefault') return 'var(--danger)'
  return palette[(i < 0 ? names.length : i) % palette.length]
}

// Diff ------------------------------------------------------------------------------------

/** Line diff of two JSON values (pretty-printed), using an LCS table. */
export function JsonDiff({ before, after }: { before: unknown; after: unknown }) {
  const a = before === undefined ? [] : JSON.stringify(sortKeys(before), null, 2).split('\n')
  const b = after === undefined ? [] : JSON.stringify(sortKeys(after), null, 2).split('\n')
  const lines = diffLines(a, b)
  return (
    <div className="diff">
      {lines.map((l, i) => (
        <div key={i} className={l.kind === '+' ? 'add' : l.kind === '-' ? 'del' : ''}>
          {l.kind === ' ' ? '  ' : l.kind + ' '}
          {l.text}
        </div>
      ))}
    </div>
  )
}

function sortKeys(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(sortKeys)
  if (v && typeof v === 'object') {
    return Object.fromEntries(
      Object.keys(v as object).sort().map((k) => [k, sortKeys((v as Record<string, unknown>)[k])]),
    )
  }
  return v
}

function diffLines(a: string[], b: string[]): { kind: ' ' | '+' | '-'; text: string }[] {
  const n = a.length
  const m = b.length
  const dp: number[][] = Array.from({ length: n + 1 }, () => new Array(m + 1).fill(0))
  for (let i = n - 1; i >= 0; i--)
    for (let j = m - 1; j >= 0; j--)
      dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1])
  const out: { kind: ' ' | '+' | '-'; text: string }[] = []
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      out.push({ kind: ' ', text: a[i] })
      i++
      j++
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      out.push({ kind: '-', text: a[i++] })
    } else {
      out.push({ kind: '+', text: b[j++] })
    }
  }
  while (i < n) out.push({ kind: '-', text: a[i++] })
  while (j < m) out.push({ kind: '+', text: b[j++] })
  return out
}

export function newId(): string {
  return Math.random().toString(36).slice(2, 10)
}
