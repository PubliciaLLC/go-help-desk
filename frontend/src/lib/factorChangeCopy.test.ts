import { describe, expect, it } from 'vitest'
import {
  ENROL_NOW_LINE,
  LAST_FACTOR_REQUIRED_HINT,
  PASSWORD_ONLY_LINE,
  REPLACE_LINE,
  SSO_LAST_FACTOR_LINE,
  endedLine,
  factorOutcomeLines,
  firstFactorEndedLine,
  refusalCopy,
  signedOutLine,
  type FactorOutcome,
} from './factorChangeCopy'

// The words after a factor change (S1, Screens). Pure, so the copy is pinned
// here and the page only renders what these return.

const base: FactorOutcome = {
  change: 'added',
  first: false,
  from: '',
  sessionsEnded: undefined,
  sessionsBox: false,
  appsEnded: false,
  lastFactor: false,
}

describe('signedOutLine', () => {
  it.each([
    [0, '"iPhone"', 'No other session had used it.'],
    [1, '"iPhone"', '1 session that signed in with "iPhone" was signed out.'],
    [3, '"iPhone"', '3 sessions that signed in with "iPhone" were signed out.'],
    [2, 'your old authenticator app', '2 sessions that signed in with your old authenticator app were signed out.'],
  ])('%i sessions from %s', (n, from, want) => {
    expect(signedOutLine(n, from)).toBe(want)
  })
})

describe('firstFactorEndedLine', () => {
  it('says nothing when no other session was ended', () => {
    expect(firstFactorEndedLine(0)).toBeNull()
  })
  it.each([
    [1, '1 other session that did not use a second step was signed out.'],
    [4, '4 other sessions that did not use a second step were signed out.'],
  ])('%i', (n, want) => {
    expect(firstFactorEndedLine(n)).toBe(want)
  })
})

describe('the fixed lines', () => {
  it('the password-only line says the sessions are signed out, not restricted', () => {
    expect(PASSWORD_ONLY_LINE).toBe('Other sessions that did not use a second step you keep are signed out too.')
  })
  it('the replace line names the old app as signed out', () => {
    expect(REPLACE_LINE).toBe('The new app replaces this one. Sessions that signed in with your old app are signed out.')
  })
  it('the enrol-now line says what is owed and what happens if they leave', () => {
    expect(ENROL_NOW_LINE).toBe(
      'You removed your last second step, and your role requires one. Set up a new one to carry on. If you leave now, you will set one up the next time you sign in.',
    )
  })
  it('the hedged pre-removal hint, and the SSO line', () => {
    expect(LAST_FACTOR_REQUIRED_HINT).toBe('If your role requires a second step, you will set up a new one straight away.')
    expect(SSO_LAST_FACTOR_LINE).toBe('Your role requires a second step when you sign in with a password. You can add one here.')
  })
})

describe('endedLine', () => {
  it.each([[0, 'Ended 0 sessions.'], [1, 'Ended 1 session.'], [5, 'Ended 5 sessions.']])('%i', (n, want) => {
    expect(endedLine(n)).toBe(want)
  })
})

describe('refusalCopy', () => {
  it('names the passkey rule for last_passkey_required', () => {
    expect(refusalCopy('last_passkey_required')).toBe('Your role requires a passkey. Add another passkey before removing this one.')
  })
  it('is null for anything else, including the retired last_factor_required', () => {
    expect(refusalCopy('last_factor_required')).toBeNull()
    expect(refusalCopy('mfa_required')).toBeNull()
    expect(refusalCopy('')).toBeNull()
  })
})

describe('factorOutcomeLines', () => {
  it('a first factor: the second factor is on, and the other sessions that did not use a second step are said', () => {
    expect(factorOutcomeLines({ ...base, first: true, change: 'added', sessionsEnded: 2 })).toEqual([
      'Your second factor is on.',
      '2 other sessions that did not use a second step were signed out.',
    ])
  })

  it('a first factor that ended nobody else says only that it is on', () => {
    expect(factorOutcomeLines({ ...base, first: true, sessionsEnded: 0 })).toEqual(['Your second factor is on.'])
  })

  it('a later add says nothing about sessions, only the apps when they went', () => {
    expect(factorOutcomeLines({ ...base, appsEnded: true })).toEqual(['Your connected apps were disconnected.'])
    expect(factorOutcomeLines(base)).toEqual([])
  })

  it('a replacement with the other sessions unticked: the signed-out line, from the old factor', () => {
    expect(factorOutcomeLines({ ...base, change: 'replaced', from: 'your old authenticator app', sessionsEnded: 2 })).toEqual([
      '2 sessions that signed in with your old authenticator app were signed out.',
    ])
    expect(factorOutcomeLines({ ...base, change: 'replaced', from: 'your old authenticator app', sessionsEnded: 0 })).toEqual([
      'No other session had used it.',
    ])
  })

  it('a removal with the other sessions ticked: how many other sessions were signed out', () => {
    expect(factorOutcomeLines({ ...base, change: 'removed', from: '"iPhone"', sessionsEnded: 3, sessionsBox: true })).toEqual([
      '3 other sessions were signed out.',
    ])
  })

  it('a removal of the last factor, with no enrolment owed, says so', () => {
    expect(factorOutcomeLines({ ...base, change: 'removed', from: '"iPhone"', sessionsEnded: 0, lastFactor: true })).toEqual([
      'No other session had used it.',
      'You removed your last second factor. Signing in now needs only your password.',
    ])
  })

  it('a removal with the apps box ticked and apps held: the apps line too', () => {
    expect(factorOutcomeLines({ ...base, change: 'removed', from: '"iPhone"', sessionsEnded: 0, appsEnded: true })).toEqual([
      'No other session had used it.',
      'Your connected apps were disconnected.',
    ])
  })
})
