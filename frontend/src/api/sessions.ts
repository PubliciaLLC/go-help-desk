import { api } from './client'

/**
 * Signs the account out of every session it holds, this one included (1.3.0,
 * `POST /me/sessions/revoke`, session only). API keys are not touched.
 *
 * Its own module, not api/auth.ts: the many page tests that replace that module
 * wholesale have no reason to know about it.
 */
export async function revokeAllSessions(): Promise<void> {
  await api.post('/me/sessions/revoke')
}
