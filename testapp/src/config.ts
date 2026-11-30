import type { EvaluationContext } from '@openfeature/web-sdk'

// API keys to try. The defaults are the development keys that docker-compose.yml bootstraps
// (BOOTSTRAP_API_KEYS); create your own under Settings → API keys in the admin.
// A client key only sees flags marked "Available to client-side SDKs"; a server key sees all.
export const environments: Record<string, { name: string; apiKey: string; kind: 'client' | 'server' }> = {
  'development-client': { name: 'Development · client key', apiKey: 'dev-client-key', kind: 'client' },
  'development-server': { name: 'Development · server key', apiKey: 'dev-api-key', kind: 'server' },
  'production-client': { name: 'Production · client key', apiKey: 'prod-client-key', kind: 'client' },
  'production-server': { name: 'Production · server key', apiKey: 'prod-api-key', kind: 'server' },
}

// Quick-pick evaluation contexts. targetingKey is the user key GOFF buckets percentages on.
export const contextPresets: Record<string, EvaluationContext> = {
  'Free user (NO)': { targetingKey: 'user-1', email: 'ola@example.com', country: 'NO', plan: 'free' },
  'Pro user (SE)': { targetingKey: 'user-2', email: 'anna@example.com', country: 'SE', plan: 'pro' },
  'Acme employee': { targetingKey: 'user-3', email: 'kari@acme.com', country: 'NO', plan: 'team' },
  'Anonymous': { targetingKey: 'anon-1', anonymous: true },
}

// Flags to evaluate even if the admin API doesn't know them (handy for testing "flag not found").
export const extraFlags: { key: string; type: FlagType }[] = [{ key: 'unknown-flag', type: 'boolean' }]

export type FlagType = 'boolean' | 'string' | 'number' | 'json'
