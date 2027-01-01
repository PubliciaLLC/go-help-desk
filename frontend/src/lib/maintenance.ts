// The maintenance state of this open tab (#873).
//
// While the server waits for `server rotate-secrets` it answers every API call
// 503 `maintenance`. The API client calls enter() on that answer, and App shows
// the maintenance screen instead of the router until /health says ok. A plain
// module, like lib/reauth.ts: the asker is an axios interceptor, with no
// component to hold the state.

let active = false
const listeners = new Set<() => void>()

export const maintenance = {
  /** Shows the maintenance screen from now on. Entering twice is one change. */
  enter() {
    if (active) return
    active = true
    for (const l of [...listeners]) l()
  },

  isActive(): boolean {
    return active
  },

  subscribe(listener: () => void): () => void {
    listeners.add(listener)
    return () => { listeners.delete(listener) }
  },
}

export type HealthState = 'ok' | 'maintenance' | 'down'

/**
 * What /health says right now. Plain fetch, not the API client: the client's
 * error handling must not be part of asking whether the server is back.
 */
export async function healthState(): Promise<HealthState> {
  try {
    const res = await fetch('/health', { cache: 'no-store', credentials: 'omit' })
    const body = await res.json().catch(() => null)
    if (res.status === 200 && body?.status === 'ok') return 'ok'
    if (res.status === 503 && body?.status === 'maintenance') return 'maintenance'
    return 'down'
  } catch {
    return 'down'
  }
}
