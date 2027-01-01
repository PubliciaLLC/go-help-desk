import { reauth } from './reauth'

// The maintenance state of this open tab (#873). Pages that hold a one-time token
// keep their page (holdsToken); see TOKEN_PAGES.
//
// While the server waits for `server rotate-secrets` it answers every API call
// 503 `maintenance`. The API client calls enter() on that answer, and App shows
// the maintenance screen instead of the router until /health says ok. A plain
// module, like lib/reauth.ts: the asker is an axios interceptor, with no
// component to hold the state.

let active = false
const listeners = new Set<() => void>()

// Pages that keep a one-time token only in memory: the URL no longer carries it,
// so a reload or a swap of the page would lose it. They keep their page.
const TOKEN_PAGES = ['/g', '/verify-email', '/reset-password']

export const HEALTH_TIMEOUT_MS = 5_000

export const maintenance = {
  /**
   * Shows the maintenance screen from now on. Entering twice is one change. A
   * pending "Confirm it's you" is refused, so its dialog does not sit over the screen.
   */
  enter() {
    if (active) return
    active = true
    reauth.settle(false)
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

/** True on a page that must keep its token in memory (see TOKEN_PAGES). */
export function holdsToken(pathname: string = window.location.pathname): boolean {
  return TOKEN_PAGES.some((p) => pathname === p || pathname.startsWith(p + '/'))
}

export type HealthState = 'ok' | 'maintenance' | 'down'

/**
 * What /health says right now. Plain fetch, not the API client: the client's
 * error handling must not be part of asking whether the server is back. An
 * answer that is neither the ok nor the maintenance body, a timeout and a
 * network error all say "down".
 */
export async function healthState(): Promise<HealthState> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), HEALTH_TIMEOUT_MS)
  try {
    const res = await fetch('/health', { cache: 'no-store', credentials: 'omit', signal: controller.signal })
    const body = await res.json().catch(() => null)
    if (res.status === 200 && body?.status === 'ok') return 'ok'
    if (res.status === 503 && body?.status === 'maintenance') return 'maintenance'
    return 'down'
  } catch {
    return 'down'
  } finally {
    clearTimeout(timer)
  }
}
