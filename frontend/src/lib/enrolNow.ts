import { rememberReturnTo } from '@/lib/returnTo'
import { useAuthStore } from '@/store/auth'

/**
 * Sends a session that owes a new second step to the sign-in page's enrolment
 * step (S1, section 4.6). It is the session that removed the account's last
 * factor, and its role requires one. The stored user is cleared first, so the
 * sign-in page does not treat the session as signed in.
 */
export function openEnrolNow(step: 'enrol_now' | 'enrol_now_passkey'): void {
  useAuthStore.getState().clear()
  // Where the person was, so the enrolment and a sign-in afterwards go back to it.
  rememberReturnTo('/account')
  window.location.assign(`/login?sso_step=${step}`)
}

/**
 * Sends a session that has just verified its code on the cleanup screen, and
 * now owes a first passkey because its role requires one (S1), to the sign-in
 * page's passkey registration step. The stored user is cleared, so the sign-in
 * page does not treat the session as signed in. Where the person was is left as
 * the cleanup screen found it, so registering returns them there.
 */
export function openPasskeyEnrolAfterCode(): void {
  useAuthStore.getState().clear()
  window.location.assign('/login?sso_step=passkey_enroll')
}
