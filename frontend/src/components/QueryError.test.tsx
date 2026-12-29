import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryError } from './QueryError'

const query = (isError: boolean) => ({ isError, error: new Error('boom'), isFetching: false, refetch: vi.fn() })

describe('QueryError', () => {
  it('shows nothing when the read did not fail', () => {
    const { container } = render(<QueryError query={query(false)} what="groups" />)
    expect(container.innerHTML).toBe('')
  })

  it('says what failed and offers to try again', async () => {
    const q = query(true)
    render(<QueryError query={q} what="groups" />)
    expect(screen.getByRole('alert').textContent).toContain('Could not load groups. Error: boom')
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(q.refetch).toHaveBeenCalledTimes(1)
  })

  // It is drawn inside forms (the Category select), and a button with no type
  // submits the form: trying a read again must not file the ticket.
  it('tries again without submitting the form around it', async () => {
    const submit = vi.fn((e) => e.preventDefault())
    render(<form onSubmit={submit}><QueryError query={query(true)} what="the categories" /></form>)
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(submit).not.toHaveBeenCalled()
  })
})
