// The words after a change to the account's second factors, and the rules for
// which of them a result earns. Pure: the Account page renders what these
// return, and the tests pin the copy here.

const sessions = (n: number) => (n === 1 ? 'session' : 'sessions')

/** Sessions that signed in with the factor that was replaced or removed. `from` is how it is named: `"iPhone"` or `your old authenticator app`. */
export function signedOutLine(n: number, from: string): string {
  if (n === 0) return 'No other session had used it.'
  return `${n} ${sessions(n)} that signed in with ${from} ${n === 1 ? 'was' : 'were'} signed out.`
}

/** Said after the account's first second factor ended the sessions that did not use a second step. `null` when it ended none. */
export function firstFactorEndedLine(n: number): string | null {
  if (n === 0) return null
  return `${n} other ${sessions(n)} that did not use a second step ${n === 1 ? 'was' : 'were'} signed out.`
}

export function endedLine(n: number): string {
  return `Ended ${n} ${sessions(n)}.`
}

/** The 409 the server answers when a removal would break the role's passkey rule, inline in the dialog. */
export function refusalCopy(code: string): string | null {
  switch (code) {
    case 'last_passkey_required':
      return 'Your role requires a passkey. Add another passkey before removing this one.'
    default:
      return null
  }
}

export const LAST_FACTOR_REMOVED = 'You removed your last second factor. Signing in now needs only your password.'

/** Said in the removal dialog of the account's last factor, before it is removed. */
export const LAST_FACTOR_REQUIRED_HINT = 'If your role requires a second step, you will set up a new one straight away.'

/** The sign-in page's line after a removal left the caller owing a new second step (/login?sso_step=enrol_now). */
export const ENROL_NOW_LINE =
  'You removed your last second step, and your role requires one. Set up a new one to carry on. If you leave now, you will set one up the next time you sign in.'

/** Said when this single sign-on session removed its last factor: its kind of sign-in owes no local factor. */
export const SSO_LAST_FACTOR_LINE = 'Your role requires a second step when you sign in with a password. You can add one here.'

export interface FactorOutcome {
  change: 'added' | 'replaced' | 'removed'
  /** The account's first second factor: it held none before this one. */
  first: boolean
  /** How the replaced or removed factor is named, for the signed-out line. */
  from: string
  /** The other sessions this change ended. Undefined when the answer did not carry it. */
  sessionsEnded?: number
  /** The "Sign out my other sessions" box was ticked. */
  sessionsBox: boolean
  /** The "Also disconnect connected apps" box was ticked and the account held apps. */
  appsEnded: boolean
  /** This removal took the account's last factor, and no new one is owed. */
  lastFactor: boolean
  /** With `lastFactor`, this session is single sign-on in a role that requires a second step: its next password sign-in will ask for one. */
  secondStepAtNextSignIn?: boolean
}

/** The lines to show after a change, in order. */
export function factorOutcomeLines(o: FactorOutcome): string[] {
  const lines: string[] = []
  if (o.first && o.change === 'added') {
    lines.push('Your second factor is on.')
    const ended = o.sessionsEnded === undefined ? null : firstFactorEndedLine(o.sessionsEnded)
    if (ended !== null) lines.push(ended)
  }

  if (o.change !== 'added' && o.sessionsEnded !== undefined) {
    if (o.sessionsBox) {
      if (o.sessionsEnded > 0) lines.push(`${o.sessionsEnded} other ${sessions(o.sessionsEnded)} ${o.sessionsEnded === 1 ? 'was' : 'were'} signed out.`)
    } else {
      lines.push(signedOutLine(o.sessionsEnded, o.from))
    }
  }

  if (o.change === 'removed' && o.lastFactor) {
    lines.push(o.secondStepAtNextSignIn ? SSO_LAST_FACTOR_LINE : LAST_FACTOR_REMOVED)
  }
  if (o.appsEnded) lines.push('Your connected apps were disconnected.')
  return lines
}

/** Said under the passkey removal: a removal ends this session's sign-in only when it was the key that signed it in. */
export const OWN_PASSKEY_LINE =
  'If this session signed in with this passkey, afterwards it must verify with another second step or sign in again.'

/** Said under the removal and replacement dialogs: the sessions that did not use a second step are signed out too. */
export const PASSWORD_ONLY_LINE = 'Other sessions that did not use a second step you keep are signed out too.'

/** Said above the replacement form: the sessions that signed in with the old app are signed out. */
export const REPLACE_LINE = 'The new app replaces this one. Sessions that signed in with your old app are signed out.'
