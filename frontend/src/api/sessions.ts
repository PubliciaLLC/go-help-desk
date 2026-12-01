import { api } from './client'

/**
 * Signs the account out of every session it holds, this one included (1.3.0,
 * `POST /me/sessions/revoke`, session only). API keys are not touched.
 *
 * `disconnectApps` is the "Also disconnect connected apps" box (H6). With it
 * the server ends the person's connections first and, if it cannot, signs
 * nobody out and answers 500 `apps_not_disconnected`. Without an option no
 * body is sent, as before.
 *
 * Its own module, not api/auth.ts: the many page tests that replace that module
 * wholesale have no reason to know about it.
 */
export async function revokeAllSessions(opts?: { disconnectApps: boolean }): Promise<void> {
  if (opts === undefined) await api.post('/me/sessions/revoke')
  else await api.post('/me/sessions/revoke', { disconnect_apps: opts.disconnectApps })
}
