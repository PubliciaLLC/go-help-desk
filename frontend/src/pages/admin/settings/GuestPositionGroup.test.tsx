import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { GuestPositionGroup } from './GuestPositionGroup'
import type { GuestPosition } from './guestPosition'

// The guest radio group on its own: three positions with their descriptions,
// the current one checked, and a choice reported as the keys it writes. The
// whole page is covered by sections/SubmissionsSection.positions.test.tsx.

function mount(value: GuestPosition, onChange = vi.fn()) {
  render(<GuestPositionGroup value={value} onChange={onChange} />)
  return onChange
}

const radio = (name: string) => screen.getByRole('radio', { name }) as HTMLInputElement
const describedBy = (name: string) => {
  const id = radio(name).getAttribute('aria-describedby')
  return id ? document.getElementById(id)?.textContent ?? '' : ''
}

describe('GuestPositionGroup', () => {
  it('is labelled as the guests group with three radios', () => {
    mount('off')
    expect(screen.getByRole('group', { name: 'Guests (people without an account)' })).toBeTruthy()
    expect(screen.getAllByRole('radio')).toHaveLength(3)
  })

  it.each([
    ['off', 'Off'],
    ['cc', 'Copy recipients only'],
    ['submission', 'Guest submission'],
  ] as Array<[GuestPosition, string]>)('marks %s as the checked choice', (value, checked) => {
    mount(value)
    for (const name of ['Off', 'Copy recipients only', 'Guest submission']) {
      expect(radio(name).checked).toBe(name === checked)
    }
  })

  it('describes each position through its radio', () => {
    mount('off')
    expect(describedBy('Copy recipients only')).toContain('People without an account can be copied on tickets')
    expect(describedBy('Guest submission')).toContain('Anyone can file a ticket with the public form')
  })

  it('the Off description says that only staff can copy people, and only people with an account', () => {
    mount('off')
    const text = describedBy('Off')
    expect(text).toContain('Only staff can copy people on tickets')
    expect(text).toContain('Only people with an account can file tickets')
  })

  it.each([
    ['Off', { guest_submission_enabled: false, guest_cc_enabled: false }, 'cc'],
    ['Copy recipients only', { guest_submission_enabled: false, guest_cc_enabled: true }, 'off'],
    ['Guest submission', { guest_submission_enabled: true }, 'off'],
  ] as Array<[string, Record<string, boolean>, GuestPosition]>)(
    'choosing %s from %s reports the keys it writes',
    async (name, writes, from) => {
      const onChange = mount(from)
      await userEvent.click(radio(name))
      expect(onChange).toHaveBeenCalledTimes(1)
      expect(onChange).toHaveBeenCalledWith(writes)
    },
  )

  it('does not report a change when the checked choice is clicked again', () => {
    const onChange = mount('cc')
    fireEvent.click(radio('Copy recipients only'))
    expect(onChange).not.toHaveBeenCalled()
  })
})
