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
})
