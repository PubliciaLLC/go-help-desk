import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { KeyLimits } from './KeyLimits'

// UXP-11: a key is narrower than the person who made it, whatever scopes it
// holds. DESIGN ("API hardening", key lifecycle) owns the list; a change here
// starts there.
describe('KeyLimits', () => {
  it('names what a key cannot do, as a list of nine', () => {
    render(<KeyLimits />)
    expect(screen.getByRole('heading', { name: /what a key can.t do/i })).toBeTruthy()
    const items = within(screen.getByRole('list')).getAllByRole('listitem')
    expect(items.map((li) => li.textContent)).toEqual([
      'sign in',
      'change a password, a second factor or a passkey',
      'create keys, OAuth clients or webhooks',
      'change any setting or the sign-in providers',
      'create or change users, group membership or group scopes',
      'follow tickets or choose followers',
      'look people up (/users/lookup)',
      'delete OAuth clients',
      "re-check a file's reputation",
    ])
  })

  it('says the limits hold whatever permissions the key has', () => {
    render(<KeyLimits />)
    expect(screen.getByText(/whatever permissions it has/i)).toBeTruthy()
  })
})
