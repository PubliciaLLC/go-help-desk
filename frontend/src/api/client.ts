import axios from 'axios'
import type { ApiError } from './types'
import { clearDismissedNotices } from '@/lib/noticeDismissal'
import { reauth } from '@/lib/reauth'

// What the interceptors remember about a request, on its own config so that a
// retry (which is the same config sent again) can be told from a first try.
declare module 'axios' {
  interface AxiosRequestConfig {
    /** The request was already sent again after a re-authentication. */
    _reauthRetried?: boolean
    /** The request was already sent again after a 401 that a re-authentication explains. */
    _sessionRetried?: boolean
    /** How many proofs had resolved when the request was sent. */
    _proofsAtSend?: number
  }
}

export const api = axios.create({
  baseURL: '/api/v1',
  withCredentials: true,
  headers: { 'Content-Type': 'application/json' },
})

// Every proof of identity (the password, an authenticator code, a passkey) is a
// session rewrite that gives the browser a new session id and deletes the old
// row. A request already on its way with the old cookie then answers 401 though
// the person is still signed in: the ticket pages poll every minute, so this is
// routine, not rare. `proofs` counts the ones that resolved; a request records
// the count when it is sent.
const PROOF_PATHS = ['/me/reauth', '/auth/local/mfa/verify', '/auth/local/passkey/finish']
let proofs = 0

function isProofCall(config: { url?: string } | undefined): boolean {
  return PROOF_PATHS.includes(config?.url ?? '')
}

api.interceptors.request.use((config) => {
  config._proofsAtSend = proofs
  return config
})

api.interceptors.response.use(
  (res) => {
    if (isProofCall(res.config)) proofs++
    return res
  },
  async (err) => {
    const config = err.config as import('axios').InternalAxiosRequestConfig | undefined

    // The server wants a fresh proof (step-up). Ask once, however many requests
    // were refused, and send this one again if the person gave it. The calls
    // that make the proof are exempt: they would wait on themselves.
    if (
      config && err.response?.status === 403 &&
      extractErrorCode(err) === 'reauth_required' &&
      !config._reauthRetried && !isProofCall(config)
    ) {
      if (await reauth.request()) {
        config._reauthRetried = true
        return api.request(config)
      }
      return Promise.reject(err)
    }

    // A 401 for a request sent before a proof resolved is the old session id,
    // not the end of the session: send it again, once, with the new cookie.
    if (
      config && err.response?.status === 401 && !isRefusedProof(err) &&
      !config._sessionRetried && (config._proofsAtSend ?? proofs) !== proofs
    ) {
      config._sessionRetried = true
      return api.request(config)
    }

    if (err.response?.status === 401 && !isRefusedProof(err)) {
      // The session is over; whoever signs in next in this tab starts fresh.
      clearDismissedNotices()
      // Redirect to login unless already there.
      if (!window.location.pathname.startsWith('/login')) {
        window.location.href = '/login'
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

function isRefusedProof(err: unknown): boolean {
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
