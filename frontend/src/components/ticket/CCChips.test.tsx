import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { CCChips } from './CCChips'

// WP-23: the "Copy recipients" chips on the new-ticket form. Each address is a
// chip with its text; a 422 that names cc[n] marks chip n and no other.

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

    const marked = screen.getByText('b@example.com').closest('li')
    expect(marked).toHaveAttribute('data-invalid', 'true')
    expect(screen.getByText('a@example.com').closest('li')).not.toHaveAttribute('data-invalid')
    expect(screen.getByText('c@example.com').closest('li')).not.toHaveAttribute('data-invalid')

    // The message is what the chip's remove button describes, so a screen
    // reader reaches the reason from the chip itself.
    const message = screen.getByText('That address cannot be copied on this ticket.')
    const remove = screen.getByRole('button', { name: 'Remove b@example.com' })
    expect(remove).toHaveAttribute('aria-describedby', message.id)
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
})
