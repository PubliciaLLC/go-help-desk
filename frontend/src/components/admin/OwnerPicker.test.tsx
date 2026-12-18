import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { AdminUser } from '@/api/types'
import { OwnerPicker } from './OwnerPicker'

// #868: the "Issue for" box is a search with a list under it. Matching accounts
// that cannot own a key are shown greyed, with the reason, and cannot be chosen.

function person(over: Partial<AdminUser>): AdminUser {
  return {
    id: 'u', email: 'x@example.com', display_name: 'X', role: 'staff', disabled: false,
    auth_type: 'local', has_password: true, mfa_enabled: false, created_at: '', updated_at: '', groups: [],
    ...over,
  }
}
const STAFF = person({ id: 'u-sam', display_name: 'Sam Staff', email: 'sam@example.com' })
const STAFF2 = person({ id: 'u-samira', display_name: 'Samira Staff', email: 'samira@example.com' })
const ADMIN = person({ id: 'u-admin', display_name: 'Sam Admin', email: 'sam.admin@example.com', role: 'admin' })
const REQUESTER = person({ id: 'u-req', display_name: 'Sam Requester', email: 'sam.req@example.com', role: 'user' })
const SERVICE = person({ id: 'u-svc', display_name: 'Sam Service', email: 'sam.svc@example.com', service_account: true })
const DISABLED = person({ id: 'u-off', display_name: 'Sam Disabled', email: 'sam.off@example.com', disabled: true })

const ADMIN_REASON = 'Administrator: a key can be issued only for a staff member or yourself'
const NOBODY_REASON =
  'Administrators, requesters and service accounts cannot own a key issued from here; leave the box empty for a key of your own.'

// The list endpoint answers every account that matches the text, whatever its
// role: the picker sends no role filter, and the rows say what they are.
function searchReturns(rows: AdminUser[]) {
  return vi.spyOn(api, 'get').mockImplementation((async (url: string) => {
    if (url === '/admin/users') return { data: rows, headers: { 'x-total-count': String(rows.length) } }
    return { data: [] }
  }) as never)
}

function box() {
  return screen.getByRole('combobox', { name: /issue for/i })
}

afterEach(() => vi.restoreAllMocks())

describe('searching', () => {
  it('sends the text with no role or service-account filter, so every kind of account comes back', async () => {
    const get = searchReturns([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    const calls = get.mock.calls.filter((c) => c[0] === '/admin/users')
    expect(calls.map((c) => (c[1] as { params: Record<string, unknown> }).params.q)).toEqual(['sam'])
    const params = (calls[0][1] as { params: Record<string, unknown> }).params
    expect(params).not.toHaveProperty('role')
    expect(params).not.toHaveProperty('service_account')
  })

  it('says Searching... while the query runs', async () => {
    vi.spyOn(api, 'get').mockImplementation((() => new Promise(() => {})) as never)
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'hes')
    expect(await screen.findByText('Searching...')).toBeTruthy()
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('says nothing matches, and why, when no account matches at all', async () => {
    searchReturns([])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'hesk')
    expect(await screen.findByText('No staff account matches "hesk".')).toBeTruthy()
    expect(screen.getByText(NOBODY_REASON)).toBeTruthy()
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('does not search for one character', async () => {
    const get = searchReturns([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 's')
    expect(get.mock.calls.filter((c) => c[0] === '/admin/users')).toHaveLength(0)
    expect(screen.queryByText('Searching...')).toBeNull()
  })
})

describe('ineligible matches', () => {
  it('shows them greyed with the reason, marked disabled, and does not choose them on click', async () => {
    searchReturns([STAFF, ADMIN, REQUESTER, SERVICE, DISABLED])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')

    const options = await screen.findAllByRole('option')
    expect(options).toHaveLength(5)
    const row = (name: string) => options.find((o) => o.textContent?.includes(name))!

    expect(within(row('Sam Admin')).getByText(ADMIN_REASON)).toBeTruthy()
    expect(within(row('Sam Requester')).getByText('Requester')).toBeTruthy()
    expect(within(row('Sam Service')).getByText('Service account')).toBeTruthy()
    expect(within(row('Sam Disabled')).getByText('Disabled')).toBeTruthy()
    for (const name of ['Sam Admin', 'Sam Requester', 'Sam Service', 'Sam Disabled']) {
      expect(row(name).getAttribute('aria-disabled')).toBe('true')
    }
    expect(row('Sam Staff').hasAttribute('aria-disabled')).toBe(false)
    expect(within(row('Sam Staff')).queryByText(/Administrator|Requester|Service account|Disabled/)).toBeNull()

    await userEvent.click(row('Sam Admin'))
    await userEvent.click(row('Sam Service'))
    expect(onChange).not.toHaveBeenCalled()
  })

  it('still shows the matches when none of them can be chosen', async () => {
    searchReturns([ADMIN])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByRole('option', { name: /Sam Admin/ })).toBeTruthy()
    expect(screen.queryByText(NOBODY_REASON)).toBeNull()
  })
})

describe('choosing', () => {
  it('chooses a staff member by click', async () => {
    searchReturns([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await userEvent.click(await screen.findByRole('option', { name: /Sam Staff/ }))
    expect(onChange).toHaveBeenCalledWith(STAFF)
  })

  it('Down and Up move over the choosable rows only, and Enter chooses', async () => {
    searchReturns([STAFF, ADMIN, STAFF2, REQUESTER])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    const first = await screen.findByRole('option', { name: /Sam Staff/ })
    const second = screen.getByRole('option', { name: /Samira Staff/ })

    await userEvent.keyboard('{ArrowDown}')
    expect(box().getAttribute('aria-activedescendant')).toBe(first.id)
    await userEvent.keyboard('{ArrowDown}')
    expect(box().getAttribute('aria-activedescendant')).toBe(second.id)
    await userEvent.keyboard('{ArrowDown}')
    expect(box().getAttribute('aria-activedescendant')).toBe(second.id)
    await userEvent.keyboard('{ArrowUp}')
    expect(box().getAttribute('aria-activedescendant')).toBe(first.id)

    await userEvent.keyboard('{Enter}')
    expect(onChange).toHaveBeenCalledWith(STAFF)
  })

  it('Enter with nothing active chooses nothing', async () => {
    searchReturns([STAFF, ADMIN])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.keyboard('{Enter}')
    expect(onChange).not.toHaveBeenCalled()
  })

  it('Escape closes the list and keeps the text', async () => {
    searchReturns([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(box().getAttribute('aria-expanded')).toBe('false')
    expect((box() as HTMLInputElement).value).toBe('sam')
    expect(onChange).not.toHaveBeenCalled()
  })

  it('Tab leaves the box and closes the list', async () => {
    searchReturns([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.tab()
    expect(document.activeElement).not.toBe(box())
    expect(box().getAttribute('aria-expanded')).toBe('false')
  })

  it('a click outside closes the list', async () => {
    searchReturns([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.click(document.body)
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('once chosen, shows the owner and Change, and Change clears the choice', async () => {
    const onChange = vi.fn()
    const { rerender } = renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    rerender(<OwnerPicker value={STAFF} onChange={onChange} />)
    expect(screen.getByText(/Issue for/).parentElement!.textContent).toMatch(/Issue for Sam Staff \(sam@example\.com, staff\)/)
    expect(screen.queryByRole('combobox')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Change' }))
    expect(onChange).toHaveBeenCalledWith(null)
  })
})

describe('the combobox pattern', () => {
  it('exposes the input as a combobox that controls a listbox of options', async () => {
    searchReturns([STAFF, STAFF2])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    expect(box().getAttribute('aria-expanded')).toBe('false')
    expect(box().getAttribute('aria-autocomplete')).toBe('list')
    expect(box().hasAttribute('aria-controls')).toBe(false)

    await userEvent.type(box(), 'sam')
    const list = await screen.findByRole('listbox')
    expect(box().getAttribute('aria-expanded')).toBe('true')
    expect(box().getAttribute('aria-controls')).toBe(list.id)
    expect(box().hasAttribute('aria-activedescendant')).toBe(false)

    const options = screen.getAllByRole('option')
    expect(options.every((o) => o.id !== '')).toBe(true)
    expect(new Set(options.map((o) => o.id)).size).toBe(2)

    await userEvent.keyboard('{ArrowDown}')
    expect(box().getAttribute('aria-activedescendant')).toBe(options[0].id)
    expect(options[0].getAttribute('aria-selected')).toBe('true')
  })

  it('announces Searching, then the number of matches, then No matches, in a polite live region', async () => {
    let answer: (v: unknown) => void = () => {}
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url !== '/admin/users') return Promise.resolve({ data: [] })
      return new Promise((resolve) => { answer = resolve })
    }) as never)
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')

    const live = screen.getByRole('status')
    expect(live.getAttribute('aria-live')).toBe('polite')
    expect(live.className).toContain('sr-only')
    expect(await screen.findByText('Searching...')).toBeTruthy()
    expect(live.textContent).toBe('Searching')

    // "Searching" shows through the pause before the request, so wait for the request.
    await waitFor(() => expect(vi.mocked(api.get)).toHaveBeenCalledWith('/admin/users', expect.anything()))
    answer({ data: [STAFF, ADMIN], headers: { 'x-total-count': '2' } })
    expect(await screen.findByRole('option', { name: /Sam Staff/ })).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('2 matches')
  })

  it('announces No matches when nothing matches', async () => {
    searchReturns([])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'hesk')
    await screen.findByText('No staff account matches "hesk".')
    expect(screen.getByRole('status').textContent).toBe('No matches')
  })
})
