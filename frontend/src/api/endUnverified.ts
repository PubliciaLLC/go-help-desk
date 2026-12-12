import { api } from './client'

/**
 * Ends every session of the account that did not use a second step (S1's
 * cleanup screen, Choice 2). The caller's own session is ended too when it is
 * one of them, and then `signed_out` is true.
 *
 * `disconnectApps` is the unticked "Also disconnect connected apps" box: the
 * body carries `disconnect_apps: true` only when it is ticked, and is `{}`
 * otherwise, as the server reads a missing flag as no.
 */
export async function endUnverifiedSessions(opts: { disconnectApps?: boolean }): Promise<{ sessions_ended: number; connections_ended: number; signed_out: boolean }> {
  const body = opts.disconnectApps ? { disconnect_apps: true } : {}
  const res = await api.post<{ sessions_ended: number; connections_ended: number; signed_out: boolean }>('/me/sessions/end-unverified', body)
  return res.data
}
