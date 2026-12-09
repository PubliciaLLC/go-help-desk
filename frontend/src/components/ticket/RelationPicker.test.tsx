import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { RelationPicker } from './RelationPicker'

// WP-23: the picker on the ticket list is a keyboard radiogroup bound to
// ?relation= (all, mine, cc). Arrow keys move and select, as a radiogroup does.

describe('RelationPicker', () => {
  it('keyboard: arrows, Home and End move the selection and the focus', async () => {
    const onChange = vi.fn()
    const user = userEvent.setup()
    renderWithQuery(<RelationPicker value="mine" onChange={onChange} />)

    const group = screen.getByRole('radiogroup', { name: /tickets/i })
    expect(group).toBeTruthy()
    expect(screen.getByRole('radio', { name: 'My requests' }).getAttribute('aria-checked')).toBe('true')

    screen.getByRole('radio', { name: 'My requests' }).focus()
    await user.keyboard('{ArrowRight}')
    expect(onChange).toHaveBeenLastCalledWith('cc')
    expect(document.activeElement).toBe(screen.getByRole('radio', { name: 'Copied to me' }))

    await user.keyboard('{Home}')
    expect(onChange).toHaveBeenLastCalledWith('all')
    expect(document.activeElement).toBe(screen.getByRole('radio', { name: 'All' }))

    await user.keyboard('{End}')
    expect(onChange).toHaveBeenLastCalledWith('cc')
  })

  it('keyboard: the checked option is the only one in the tab order', () => {
    renderWithQuery(<RelationPicker value="cc" onChange={vi.fn()} />)
    expect(screen.getByRole('radio', { name: 'Copied to me' }).getAttribute('tabindex')).toBe('0')
    expect(screen.getByRole('radio', { name: 'All' }).getAttribute('tabindex')).toBe('-1')
    expect(screen.getByRole('radio', { name: 'My requests' }).getAttribute('tabindex')).toBe('-1')
  })

  it('has no axe violations', async () => {
    const { container } = renderWithQuery(<RelationPicker value="all" onChange={vi.fn()} />)
    const result = await axe.run(container)
    expect(result.violations).toEqual([])
  })
})
