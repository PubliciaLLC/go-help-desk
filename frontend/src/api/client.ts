import axios from 'axios'
import type { ApiError } from './types'
import { clearDismissedNotices } from '@/lib/noticeDismissal'
import { maintenance } from '@/lib/maintenance'
import { reauth } from '@/lib/reauth'

// What the interceptors remember about a request, on its own config so that a
// retry (which is the same config sent again) can be told from a first try.
declare module 'axios' {
  interface AxiosRequestConfig {
    /** The request was already sent again after a re-authentication. */
    _reauthRetried?: boolean
    /** The server asks every time, for a proof given here (not through single sign-on). */
    _localProof?: boolean
    /** The request was already sent again after a 401 that a rotation explains. */
    _sessionRetried?: boolean
    /** The request was already sent again after a refusal that a later proof explains. */
    _lateResent?: boolean
    /** How many session rotations had settled when the request was sent. */
    _proofsAtSend?: number
    /** The request rotates the session and has not settled yet. */
    _rotates?: boolean
  }
}
import { rememberReturnTo } from '@/lib/returnTo'

export const api = axios.create({
  baseURL: '/api/v1',
  withCredentials: true,
  headers: { 'Content-Type': 'application/json' },
})

// Every proof of identity (the password, an authenticator code, a passkey) and
// every step-up route that rewrites the session is a session rotation: the
// browser gets a new session id and the old row is deleted. A request already
// on its way with the old cookie then answers 401 though the person is still
// signed in: the ticket pages poll every minute, so this is routine, not rare.
//
// `rotations` counts the calls that have settled, WHETHER THEY SUCCEEDED OR NOT
// (a refused passkey finish has rotated the session before it gave its verdict);
// a request records the count when it is sent. `inFlight` counts the ones that
// are still on their way: their 401 siblings can arrive first, because the server
// deletes the old row before it answers the call that rotated it.
//
// Matched on the exact pathname, ignoring the query (`/finish?name=Laptop`).
const ROTATING_PATHS = [
  '/me/reauth',
  '/auth/local/mfa/verify',
  '/auth/local/passkey/start',
  '/auth/local/passkey/finish',
  '/me/password', // PATCH only: see rotatesSession
  '/me/mfa/enroll',
  '/me/mfa/enroll/confirm',
  '/me/passkeys/register/start',
  '/me/passkeys/register/finish',
]

// The calls that ARE the proof. They never open the dialog (they would wait on
// themselves).
const PROOF_PATHS = ['/me/reauth', '/auth/local/mfa/verify', '/auth/local/passkey/finish']

// Never sent again after a 401: the login page's own answer to a wrong password,
// and the budget behind it is charged once.
const NO_SESSION_RETRY = ['/auth/local/login']

let rotations = 0
let inFlight = 0
let idle: Array<() => void> = []

function pathOf(config: { url?: string } | undefined): string {
  const url = config?.url ?? ''
  const end = url.search(/[?#]/)
  return end === -1 ? url : url.slice(0, end)
}

// DELETE /me/passkeys/{id} rotates the session when the removal restricts the
// caller or the person ticks "sign out my other sessions" (the epoch moves), so
// it is matched by method and shape, not by the exact list above.
const PASSKEY_DELETE = /^\/me\/passkeys\/[^/]+$/

function rotatesSession(config: { url?: string; method?: string } | undefined): boolean {
  const path = pathOf(config)
  const method = (config?.method ?? 'get').toLowerCase()
  if (method === 'delete' && PASSKEY_DELETE.test(path)) return true
  if (!ROTATING_PATHS.includes(path)) return false
  return path !== '/me/password' || method === 'patch'
}

function isProofCall(config: { url?: string } | undefined): boolean {
  return PROOF_PATHS.includes(pathOf(config))
}

/**
 * How many session-rotating calls have settled in this tab. Rises by one per
 * call, however it ended. Read-only: a caller compares two readings to learn
 * whether the session id changed underneath it (see registrationUsable).
 */
export function rotationCount(): number {
  return rotations
}

let proofs = 0

/**
 * How many "Confirm it's you" dialogs have been answered with a proof in this
 * tab, each one followed by a send of the refused request. Read-only: a caller
 * compares two readings to learn whether a proof was needed during its call
 * (prepareRegistration, #632).
 */
export function proofsAnswered(): number {
  return proofs
}

// Counts a rotating call once, when it settles, however it settled.
function settleRotation(config: { _rotates?: boolean } | undefined) {
  if (!config?._rotates) return
  config._rotates = false
  rotations++
  inFlight--
  if (inFlight === 0) {
    const waiting = idle
    idle = []
    for (const resolve of waiting) resolve()
  }
}

// Resolves when no rotating call is on its way (at once when none is).
function rotationsSettled(): Promise<void> {
  if (inFlight === 0) return Promise.resolve()
  return new Promise<void>((resolve) => { idle.push(resolve) })
}

api.interceptors.request.use((config) => {
  config._proofsAtSend = rotations
  config._rotates = rotatesSession(config)
  if (config._rotates) inFlight++
  return config
})

api.interceptors.response.use(
  (res) => {
    settleRotation(res.config)
    return res
  },
  async (err) => {
    const config = err.config as import('axios').InternalAxiosRequestConfig | undefined
    // A call that rotated the session answers for itself: its own 401 is not
    // an old cookie, and it is never sent twice.
    const wasRotation = config?._rotates === true
    settleRotation(config)

    // The server is waiting for a secrets rotation (#873): an open tab shows
    // the maintenance screen, except a page that holds a one-time token (holdsToken),
    // and never sends the person to sign in, which the server would refuse the same way.
    if (err.response?.status === 503 && extractErrorCode(err) === 'maintenance') {
      maintenance.enter()
      return Promise.reject(err)
    }

    // The server wants a fresh proof (step-up). Ask once, however many requests
    // were refused, and send this one again if the person gave it. The calls
    // that make the proof are exempt: they would wait on themselves.
    if (
      config && err.response?.status === 403 &&
      extractErrorCode(err) === 'reauth_required' &&
      !config._reauthRetried && !isProofCall(config)
    ) {
      // A refusal for a request sent before a proof that has landed since is
      // the old news: the person has just answered. Send it again, without
      // asking, once; a refusal of that resend asks as usual.
      if (!config._lateResent && (config._proofsAtSend ?? rotations) !== rotations) {
        config._lateResent = true
        return api.request(config)
      }
      if (await reauth.request({ local: config._localProof })) {
        proofs++
        config._reauthRetried = true
        return api.request(config)
      }
      return Promise.reject(err)
    }

    // A restricted session (S1) may reach only the cleanup screen: any 403 that
    // says so sends the browser there, and the address it was on is kept, so a
    // successful verification goes back to it. The screen is never sent to
    // itself. Every other 403 is left to its caller, as before.
    if (err.response?.status === 403 && extractErrorCode(err) === 'mfa_cleanup_required') {
      if (!window.location.pathname.startsWith('/mfa-cleanup')) {
        rememberReturnTo(window.location.pathname + window.location.search)
        window.location.href = '/mfa-cleanup'
      }
      return Promise.reject(err)
    }

    // A 401 for a request sent before a rotation is the old session id, not the
    // end of the session: send it again, once, with the new cookie. A rotation
    // that is still on its way is waited for first.
    if (
      config && err.response?.status === 401 && !isRefusedProof(err) &&
      !config._sessionRetried && !wasRotation && !NO_SESSION_RETRY.includes(pathOf(config))
    ) {
      const rotated = (config._proofsAtSend ?? rotations) !== rotations
      if (rotated || inFlight > 0) {
        config._sessionRetried = true
        await rotationsSettled()
        return api.request(config)
      }
    }

    if (err.response?.status === 401 && !isRefusedProof(err)) {
      // The session is over; whoever signs in next in this tab starts fresh.
      clearDismissedNotices()
      // Redirect to login unless already there. A suspected cloned passkey ended
      // every session the account holds: the sign-in page says why, by code, and
      // never from text the server sent.
      if (!window.location.pathname.startsWith('/login')) {
        // Where they were going, query included: the consent page is its
        // query. Read and cleared by the next sign-in (lib/returnTo.ts).
        rememberReturnTo(window.location.pathname + window.location.search)
        window.location.href = extractErrorCode(err) === 'passkey_suspect' ? '/login?error=passkey_suspect' : '/login'
      }
    }
    return Promise.reject(err)
  }
)

// 401s that answer something the person just tried to prove, on a session that
// is still good: a wrong second-factor code, a passkey the server refused. The
// account page asks for these mid-session (#336), and sending someone to the
// login page for a mistyped digit loses what they were doing. The login page
// never needed this because it is already where they would be sent.
const REFUSED_PROOF = ['invalid_mfa_code', 'assertion_refused']

export function isRefusedProof(err: unknown): boolean {
  return REFUSED_PROOF.includes(extractErrorCode(err))
}

/**
 * The API error CODE from a failed call — `token_expired`, `email_taken` and
 * so on — or an empty string when there is not one.
 *
 * Separate from `extractError`, which returns the human message. Comparing
 * that message to a code is the mistake this exists to stop: the verify-email
 * page did exactly that, so its "your link has expired" branch could never
 * fire and an expired link was always reported as invalid or already used.
 */
export function extractErrorCode(err: unknown): string {
  if (axios.isAxiosError(err)) {
    const data = err.response?.data as ApiError | undefined
    return data?.error?.code ?? ''
  }
  return ''
}

export function extractError(err: unknown): string {
  if (axios.isAxiosError(err)) {
    const data = err.response?.data as ApiError | undefined
    return data?.error?.message ?? err.message
  }
  return String(err)
}

/**
 * The status and the server's own message from a failed API call.
 *
 * Both empty for anything that is not an axios failure, and `message` empty
 * when the response carried no API error body — a 503 from a proxy in front of
 * the app is the case that matters, because "Request failed with status code
 * 503" is not a sentence to show a reader. A caller that can say something
 * better for a given status then knows that it should.
 */
export function apiRefusal(err: unknown): { status?: number; message?: string } {
  if (!axios.isAxiosError(err)) return {}
  const data = err.response?.data as ApiError | undefined
  return { status: err.response?.status, message: data?.error?.message }
}

// POST /me/cc-link: trades a converted copy's link for the ticket it opens
// (WP-24). Session only. A restricted session is refused by the 403 handler
// above before the caller sees it; a link that does not match answers the
// generic 404.
export async function redeemCCLink(token: string): Promise<{ ticket_id: string }> {
  const res = await api.post<{ ticket_id: string }>('/me/cc-link', { token })
  return res.data
}
