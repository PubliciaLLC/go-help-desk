import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { FailedEmailSection } from './FailedEmailSection'

// content-6: mail the server gave up on can be sent again.

function mockFailed(count: () => number | undefined) {
  return vi.spyOn(api, 'get').mockImplementation((() =>
    Promise.resolve({ data: { email: { enabled: true, failed_count: count() } } })) as never)
}

const heading = () => screen.queryByRole('heading', { name: 'Unsent email' })

afterEach(() => vi.restoreAllMocks())

describe('FailedEmailSection', () => {
  it.each([0, undefined])('is hidden when the count is %s', async (n) => {
    const get = mockFailed(() => n)
    renderWithQuery(<FailedEmailSection />)
    await waitFor(() => expect(get).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 0))
    expect(heading()).toBeNull()
  })

  it('asks first, sends again, says how many, and reads the warnings again', async () => {
    let failed = 2
    mockFailed(() => failed)
    const post = vi.spyOn(api, 'post').mockImplementation((() => {
      failed = 0
      return Promise.resolve({ data: { queued: 2 } })
    }) as never)
    renderWithQuery(<FailedEmailSection />)

    await screen.findByText(/2 emails could not be sent/)
    await userEvent.click(screen.getByRole('button', { name: 'Send again' }))
    expect(screen.getByText(/up to 30 days old/)).toBeTruthy()
    expect(post).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Send them' }))

    expect(post).toHaveBeenCalledWith('/admin/email/resend-failed')
    await screen.findByText('2 emails queued to be sent.')
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Send again' })).toBeNull())
  })

  it('shows a refusal', async () => {
    mockFailed(() => 1)
    vi.spyOn(api, 'post').mockRejectedValue({
      isAxiosError: true,
      response: { data: { error: { code: 'email_not_configured', message: 'email is not configured' } } },
    })
    renderWithQuery(<FailedEmailSection />)

    await screen.findByText(/1 email could not be sent/)
    await userEvent.click(screen.getByRole('button', { name: 'Send again' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send them' }))
    expect((await screen.findByRole('alert')).textContent).toContain('email is not configured')
  })
})
