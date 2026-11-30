export function ClientSideCheckbox({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div>
      <label className="check">
        <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
        Available to client-side SDKs
      </label>
      <p className="small muted check-help">
        Browsers and mobile apps use client API keys, which only see flags with this on. Their keys are public, so leave it
        off for flags whose rules or values shouldn't be visible to end users.
      </p>
    </div>
  )
}
