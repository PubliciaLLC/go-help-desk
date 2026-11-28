import { api } from './client'
import type {
  ConnectApproveInput,
  ConnectRedirect,
  ConnectRequestAnswer,
} from './types'

// The consent page's three calls (H6). The handle is a one-time secret that
// names a pending request, so it travels in the body and never in a path: a
// path lands in the request log (src/api/pathSegments.test.ts checks that no
// path here is built from a variable at all).

/** What the request is: an error to carry back to the app, or the details to ask about. Needs a session for the latter. */
export async function requestConsent(handle: string): Promise<ConnectRequestAnswer> {
  const res = await api.post<ConnectRequestAnswer>('/connect/request', { handle })
  return res.data
}

/** Allow it. Answers with the app's callback address, code included. */
export async function approveConsent(input: ConnectApproveInput): Promise<ConnectRedirect> {
  const res = await api.post<ConnectRedirect>('/connect/approve', input)
  return res.data
}

/** Cancel it. Answers with the app's callback address carrying `access_denied`. No session needed. */
export async function denyConsent(handle: string): Promise<ConnectRedirect> {
  const res = await api.post<ConnectRedirect>('/connect/deny', { handle })
  return res.data
}
