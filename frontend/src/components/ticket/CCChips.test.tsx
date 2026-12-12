import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { CCChips } from './CCChips'

// WP-23: the "Copy recipients" chips on the new-ticket form. Each address is a
// chip with its text; a 422 that names cc[n] marks chip n and no other.

// The chip that shows an address.
function chip(address: string): HTMLElement {
  return screen.getByText(address).closest('li') as HTMLElement
}

describe('CCChips', () => {
  it('marksFieldError: the chip the server names is marked, and the others are not', () => {
    renderWithQuery(
      <CCChips
        value={['a@example.com', 'b@example.com', 'c@example.com']}
        onChange={vi.fn()}
        errorIndex={1}
        errorMessage="That address cannot be copied on this ticket."
      />,
    )

    expect(chip('b@example.com').getAttribute('data-invalid')).toBe('true')
    expect(chip('a@example.com').hasAttribute('data-invalid')).toBe(false)
    expect(chip('c@example.com').hasAttribute('data-invalid')).toBe(false)

    // The message is what the chip's remove button describes, so a screen
    // reader reaches the reason from the chip itself.
    const message = screen.getByText('That address cannot be copied on this ticket.')
    const remove = screen.getByRole('button', { name: 'Remove b@example.com' })
    expect(remove.getAttribute('aria-describedby')).toBe(message.id)
  })

  it('adds on Enter, refuses a duplicate, and removes by name', async () => {
    const onChange = vi.fn()
    const user = userEvent.setup()
    renderWithQuery(<CCChips value={['a@example.com']} onChange={onChange} />)

    const input = screen.getByLabelText(/copy recipients/i)
    await user.type(input, 'a@example.com{Enter}')
    expect(onChange).not.toHaveBeenCalled()

    await user.type(input, 'new@example.com{Enter}')
    expect(onChange).toHaveBeenLastCalledWith(['a@example.com', 'new@example.com'])

    await user.click(screen.getByRole('button', { name: 'Remove a@example.com' }))
    expect(onChange).toHaveBeenLastCalledWith([])
  })

  // G7 r1 (S4.3): the chips have an axe check, as WP-23 names.
  it('has no axe violations with a marked chip', async () => {
    const { container } = renderWithQuery(
      <CCChips
        value={['a@example.com', 'b@example.com']}
        onChange={vi.fn()}
        errorIndex={1}
        errorMessage="That address cannot be copied on this ticket."
      />,
    )

    const result = await axe.run(container)
    expect(result.violations).toEqual([])
  })
})
