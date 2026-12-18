import { rememberReturnTo } from '@/lib/returnTo'

/**
 * Sends a session that was left needing a factor to the cleanup screen (S1).
 * `removedPasskey` is set when the removal was of the passkey this session
 * signed in with, so the screen can say so.
 */
export function openMfaCleanup({ removedPasskey }: { removedPasskey: boolean }): void {
  // Where the person was, so a verified proof goes back to it (lib/returnTo.ts).
  // Not the cleanup screen itself: that would send a verified person back to it.
  const { pathname, search } = window.location
  if (!pathname.startsWith('/mfa-cleanup')) rememberReturnTo(pathname + search)
  window.location.assign('/mfa-cleanup' + (removedPasskey ? '?removedPasskey=1' : ''))
}
