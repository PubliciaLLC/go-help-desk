import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { AfterUpgradePage } from './AfterUpgradePage'

// The post-upgrade wizard note: edge cases 3, 11 and 14, and rule 15.

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

let stored: Record<string, unknown>

function serve(opts: { extrasFail?: boolean } = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: { ...stored } })
    if (opts.extrasFail) return Promise.reject(new Error(`cannot read ${url}`))
    return Promise.resolve({ data: {} })
  }) as never)
  return vi.spyOn(api, 'patch').mockImplementation(((_url: string, body: Record<string, unknown>) => {
    stored = { ...stored, ...body }
    return Promise.resolve({ data: undefined })
  }) as never)
}

const DAYS = 'Days before an old password must be reset'
const title = () => screen.getByRole('heading', { level: 2 }).textContent
const press = (name: string) => userEvent.click(screen.getByRole('button', { name }))
async function opened() {
  const view = renderWithQuery(<AfterUpgradePage />)
  await screen.findByRole('heading', { level: 2 })
  return view
}
// Skip from the first step to the named one.
async function skipTo(name: string) {
  for (let i = 0; i < 7 && title() !== name; i++) await press('Skip')
  expect(title()).toBe(name)
}

beforeEach(() => {
  stored = {}
})
afterEach(() => vi.restoreAllMocks())

describe('the post-upgrade wizard', () => {
  it('left after two saved steps, it has not been marked seen and shows the saved values', async () => {
    const patch = serve()
    const view = await opened()
    await userEvent.click(screen.getByRole('checkbox'))
    await press('Next')
    await waitFor(() => expect(title()).toBe('Staff email notifications'))
    await userEvent.selectOptions(screen.getByRole('combobox'), 'on')
    await press('Next')
    await waitFor(() => expect(title()).toBe('Staff API keys'))
    expect(patch).toHaveBeenCalledTimes(2)
    expect(stored).not.toHaveProperty('post_upgrade_130_seen')

    view.unmount()
    await opened()
    expect(title()).toBe('Weekly check for new releases')
    expect((screen.getByRole('checkbox') as HTMLInputElement).checked).toBe(true)
  })

  it('sends a saved step again after Back and Next', async () => {
    const patch = serve()
    await opened()
    await userEvent.click(screen.getByRole('checkbox'))
    await press('Next')
    await waitFor(() => expect(title()).toBe('Staff email notifications'))
    await press('Back')
    await press('Next')
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(2))
    expect(patch.mock.calls.map((c) => c[1])).toEqual([{ update_check_enabled: true }, { update_check_enabled: true }])
  })

  it('holds the reset window between 0 and 365 while typing and raises it to 1 on leaving', async () => {
    serve()
    await opened()
    await skipTo('Reset window for old passwords')
    const days = screen.getByLabelText(DAYS) as HTMLInputElement
    fireEvent.change(days, { target: { value: '999' } })
    expect(days.value).toBe('365')
    fireEvent.change(days, { target: { value: '-4' } })
    expect(days.value).toBe('0')
    fireEvent.change(days, { target: { value: '' } })
    expect(days.value).toBe('0')
    fireEvent.blur(days)
    expect(days.value).toBe('1')
  })

  it('never sends a reset window of 0, even from a field that was not left', async () => {
    const patch = serve()
    await opened()
    await skipTo('Reset window for old passwords')
    fireEvent.change(screen.getByLabelText(DAYS), { target: { value: '' } })
    // fireEvent.click moves no focus, so the field's own correction does not run.
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch.mock.calls[0][1]).toEqual({ password_rehash_grace_days: 1 })
  })

  it('answers every step when the extra reads fail, leaving their notes out', async () => {
    const patch = serve({ extrasFail: true })
    await opened()
    await skipTo('AI assistant connections')
    expect((screen.getByRole('checkbox') as HTMLInputElement).disabled).toBe(false)
    await press('Skip')
    expect(title()).toBe('Reset window for old passwords')
    expect(screen.queryByText(/old password\.|on an old password|accounts? (is|are) still/i)).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
    fireEvent.change(screen.getByLabelText(DAYS), { target: { value: '45' } })
    await press('Next')
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/settings', { password_rehash_grace_days: 45 }))
  })
})
