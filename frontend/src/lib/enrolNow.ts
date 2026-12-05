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
