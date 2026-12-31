import { api } from './client'
import type { EnrollConfirmResult, User } from './types'

export interface LoginResponse {
  user: User
  mfa_needed: boolean
  /**
   * The account holds passkeys and no authenticator app, so the second factor
   * is a key rather than a code. Never true at the same time as `mfa_needed`:
   * the server picks one gate.
   */
  passkey_needed: boolean
  mfa_enrollment_needed: boolean
  /**
   * This role must use a passkey (#616) and the account has none: register one.
   * With `mfa_needed` also true it means verify the authenticator code first,
   * then register a key. Never true together with `mfa_enrollment_needed`.
   * Absent from a server that predates it: read as false.
   */
  passkey_enrollment_needed?: boolean
  /**
   * The account still holds a password someone else chose: it was unlocked
   * from the server console or an administrator reset it (#497). The session
   * may only change the password; every other route answers 403
   * password_change_required until it has.
   */
  password_change_required?: boolean
}

export async function login(email: string, password: string): Promise<LoginResponse> {
  const res = await api.post<LoginResponse>('/auth/local/login', { email, password })
  return res.data
}

/**
 * Links the single sign-on identity a SAML sign-in parked in this browser's
 * session, once the person has signed in locally as the account it belongs to
 * (SAML, step 2: an administrator who has a password confirms a new NameID with
 * it). 204 when linked; a refusal is an API error whose code the login page maps
 * to its own fixed text.
 */
export async function confirmSAMLRelink(): Promise<void> {
  await api.post('/auth/saml/relink')
}

export async function logout(): Promise<void> {
  await api.post('/auth/local/logout')
}

export interface MFAVerifyAnswer {
  /**
   * A restricted session in a passkey-required role whose account holds no
   * passkey: the code was right and the session owes a first passkey (S1).
   * Absent on the usual 204.
   */
  passkey_enrollment_needed?: boolean
}

export async function verifyMFA(code: string): Promise<MFAVerifyAnswer> {
  const res = await api.post<MFAVerifyAnswer | ''>('/auth/local/mfa/verify', { code })
  return res.data || {}
}

export async function getMe(): Promise<User> {
  const res = await api.get<User>('/me')
  return res.data
}

// disconnectApps is the "Also disconnect connected apps" box: sent only when
// the page asked, so a caller that never heard of it sends what it always did.
export async function changePassword(current: string, next: string, disconnectApps?: boolean): Promise<void> {
  await api.patch('/me/password', {
    current_password: current,
    new_password: next,
    ...(disconnectApps === undefined ? {} : { disconnect_apps: disconnectApps }),
  })
}

export async function enrollMFAStart(): Promise<{ secret: string; qr_url: string; qr_data_url: string }> {
  const res = await api.post('/me/mfa/enroll')
  return res.data
}

// The two boxes of a factor change (S1). Each is sent only when ticked, so a
// caller that asks for neither sends the body it always did.
export async function enrollMFAConfirm(
  code: string,
  opts: { disconnectOtherSessions?: boolean; disconnectApps?: boolean } = {},
): Promise<EnrollConfirmResult> {
  const res = await api.post<EnrollConfirmResult>('/me/mfa/enroll/confirm', {
    code,
    ...(opts.disconnectOtherSessions ? { disconnect_other_sessions: true } : {}),
    ...(opts.disconnectApps ? { disconnect_apps: true } : {}),
  })
  return res.data
}

export interface SignupStatus {
  enabled: boolean
  open_registration: boolean
  saml_enabled: boolean
}

export async function getSignupStatus(): Promise<SignupStatus> {
  const res = await api.get<SignupStatus>('/auth/signup/status')
  return res.data
}

// The address only (#360, #374): the name and password are chosen on the
// verification page, so a second signup for the same address cannot choose
// them for the owner.
export async function signup(email: string): Promise<void> {
  await api.post('/auth/signup', { email })
}

// What a verification link is for, without using it (#370).
export async function lookupVerification(token: string): Promise<{ email: string }> {
  const res = await api.get<{ email: string }>('/auth/verify-email', { headers: { 'X-Verification-Token': token } })
  return res.data
}

export async function verifyEmail(token: string, displayName: string, password: string): Promise<LoginResponse> {
  const res = await api.post<LoginResponse>('/auth/verify-email', { token, display_name: displayName, password })
  return res.data
}

// Asks for a link to choose a new password (#451). The server answers 202
// whether or not the address has an account, so there is nothing to return.
export async function requestPasswordReset(email: string): Promise<void> {
  await api.post('/auth/forgot-password', { email })
}

// Chooses the new password a mailed link was for. It signs nobody in: the
// person goes back to the sign-in page (#451).
export async function resetPassword(token: string, password: string): Promise<void> {
  await api.post('/auth/reset-password', { token, password })
}

export interface AuthProvider {
  name: string
  enabled: boolean
}

export interface AuthProviders {
  providers: AuthProvider[]
  /**
   * False when the server has passkeys off because BASE_URL cannot be a
   * passkey domain (#494). Absent from a server that predates it: read as on.
   */
  passkeys?: boolean
  /**
   * True when the server can email a password reset link (#451), so the
   * sign-in page offers "Forgot password?". Absent from a server that predates
   * it: read as off.
   */
  password_reset?: boolean
  /**
   * True when "Require SAML for staff and users" is on: password and OIDC
   * sign-in are limited to administrators. Absent from a server that predates
   * it: read as off.
   */
  local_admin_only?: boolean
}

export async function getAuthProviders(): Promise<AuthProviders> {
  const res = await api.get<AuthProviders>('/auth/providers')
  return res.data
}


/**
 * Proves the password again for a session that is already signed in (step-up,
 * 1.3.0). 204 on success, and the session id changes. The refusals worth
 * naming: 400 `invalid_current_password`, 429 when the password budget is
 * spent, 409 `no_password` and 403 `password_not_allowed` for an account that
 * cannot use one (the methods list should not have offered it).
 */
export async function reauthWithPassword(password: string): Promise<void> {
  await api.post('/me/reauth', { password })
}
