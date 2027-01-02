import { describe, expect, it, vi, afterEach } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { onlineManager } from '@tanstack/react-query'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { AdminUser } from '@/api/types'
import { OwnerPicker } from './OwnerPicker'

// #868: the "Issue for" box is a search with a list under it. Staff can be
// chosen; administrators are shown greyed with the reason. Requesters and
// service accounts are never listed: the server refuses them as owners.

function person(over: Partial<AdminUser>): AdminUser {
  return {
    id: 'u', email: 'x@example.com', display_name: 'X', role: 'staff', disabled: false,
    auth_type: 'local', has_password: true, mfa_enabled: false, created_at: '', updated_at: '', groups: [],
    ...over,
  }
}
const STAFF = person({ id: 'u-sam', display_name: 'Sam Staff', email: 'sam@example.com' })
const STAFF2 = person({ id: 'u-samira', display_name: 'Samira Staff', email: 'samira@example.com' })
const DISABLED_STAFF = person({ id: 'u-off', display_name: 'Sam Disabled', email: 'sam.off@example.com', disabled: true })
const ADMIN = person({ id: 'u-admin', display_name: 'Sam Admin', email: 'sam.admin@example.com', role: 'admin' })
const DISABLED_ADMIN = person({ id: 'u-locked', display_name: 'Sam Locked', email: 'sam.locked@example.com', role: 'admin', disabled: true })
const REQUESTER = person({ id: 'u-req', display_name: 'Sam Requester', email: 'sam.req@example.com', role: 'user' })
const SERVICE = person({ id: 'u-svc', display_name: 'Sam Service', email: 'sam.svc@example.com', service_account: true })

const ADMIN_REASON = 'Administrator: a key can be issued only for a staff member or yourself'
const NOBODY_REASON =
  'Only staff members can have a key issued for them here. Administrators can make their own key, and requesters and service accounts cannot have keys.'

type Params = { role?: string; service_account?: boolean; per_page?: number; q?: string }

// The list endpoint, as the server answers it: filtered by the role and the
// service-account flag the picker sends, paged by per_page, with the total in
// X-Total-Count. The text is not filtered here; each test chooses its rows.
function serve(all: AdminUser[], failing: string[] = []) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string, cfg: { params: Params }) => {
    if (url !== '/admin/users') return Promise.resolve({ data: [] })
    const p = cfg.params
    if (p.role && failing.includes(p.role)) return Promise.reject(new Error('down'))
    const rows = all.filter((u) => (p.role ? u.role === p.role : true) && (p.service_account === false ? !u.service_account : true))
    return Promise.resolve({ data: rows.slice(0, p.per_page ?? 50), headers: { 'x-total-count': String(rows.length) } })
  }) as never)
}

function staffs(n: number) {
  return Array.from({ length: n }, (_, i) => person({ id: `s${i}`, display_name: `Staffer ${i}`, email: `s${i}@example.com` }))
}
function admins(n: number) {
  return Array.from({ length: n }, (_, i) => person({ id: `a${i}`, display_name: `Admin ${i}`, email: `a${i}@example.com`, role: 'admin' }))
}

function calls() {
  return vi.mocked(api.get).mock.calls.filter((c) => c[0] === '/admin/users').map((c) => (c[1] as { params: Params }).params)
}

function box() {
  return screen.getByRole('combobox', { name: /issue for/i })
}

// Stateful, so the value really changes, as the page's does.
function Harness() {
  const [v, setV] = useState<AdminUser | null>(null)
  return (
    <>
      <OwnerPicker value={v} onChange={setV} />
      <button type="button">Elsewhere</button>
    </>
  )
}

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({ user: null })
})

describe('searching', () => {
  it('asks for staff, and for administrators, with the text and nothing else', async () => {
    serve([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    expect(calls()).toEqual(expect.arrayContaining([
      { page: 1, per_page: 50, q: 'sam', role: 'staff', service_account: false },
      { page: 1, per_page: 10, q: 'sam', role: 'admin', service_account: false },
    ]))
    // One request per query, after the pause: no request for the partial text.
    expect(calls().map((p) => p.q)).toEqual(['sam', 'sam'])
  })

  it('says Searching... while either query runs', async () => {
    vi.spyOn(api, 'get').mockImplementation((() => new Promise(() => {})) as never)
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'hes')
    expect(await screen.findByText('Searching...')).toBeTruthy()
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('says Searching... while one query has answered and the other is still pending', async () => {
    vi.spyOn(api, 'get').mockImplementation(((_url: string, cfg: { params: Params }) =>
      cfg.params.role === 'staff'
        ? Promise.resolve({ data: [STAFF], headers: { 'x-total-count': '1' } })
        : new Promise(() => {})) as never)
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByText('Searching...')).toBeTruthy()
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(screen.getByRole('status').textContent).toBe('Searching')
  })

  it('does not say nothing matches while the search is paused offline', async () => {
    serve([STAFF])
    onlineManager.setOnline(false)
    try {
      renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
      await userEvent.type(box(), 'sam')
      // Past the pause, so the request has been made and is paused, not merely debounced.
      await new Promise((r) => setTimeout(r, 400))
      expect(screen.getByText('Searching...')).toBeTruthy()
      expect(screen.queryByText(/No staff account matches/)).toBeNull()
      onlineManager.setOnline(true)
      expect(await screen.findByRole('option', { name: /Sam Staff/ })).toBeTruthy()
    } finally {
      onlineManager.setOnline(true)
    }
  })

  it('says no staff account matches, and why, when no staff account matches', async () => {
    serve([])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'hesk')
    expect(await screen.findByText('No staff account matches "hesk".')).toBeTruthy()
    expect(screen.getByText(NOBODY_REASON)).toBeTruthy()
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('still says no staff account matches when only an administrator does, and lists that administrator greyed', async () => {
    serve([ADMIN])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByRole('option', { name: /Sam Admin/ })).toBeTruthy()
    expect(screen.getByText('No staff account matches "sam".')).toBeTruthy()
  })

  it('does not search for one character', async () => {
    serve([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 's')
    expect(calls()).toHaveLength(0)
    expect(screen.queryByText('Searching...')).toBeNull()
  })

  it('a slow answer for an older search cannot replace the newer one', async () => {
    const pending = new Map<string, (v: unknown) => void>()
    vi.spyOn(api, 'get').mockImplementation(((_url: string, cfg: { params: Params }) => {
      if (cfg.params.role === 'admin') return Promise.resolve({ data: [], headers: { 'x-total-count': '0' } })
      return new Promise((resolve) => pending.set(String(cfg.params.q), resolve))
    }) as never)
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await waitFor(() => expect(pending.has('sam')).toBe(true))
    await userEvent.type(box(), 'u')
    await waitFor(() => expect(pending.has('samu')).toBe(true))

    pending.get('samu')!({ data: [STAFF2], headers: { 'x-total-count': '1' } })
    expect(await screen.findByRole('option', { name: /Samira Staff/ })).toBeTruthy()
    pending.get('sam')!({ data: [STAFF], headers: { 'x-total-count': '1' } })
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByRole('option', { name: /Sam Staff/ })).toBeNull()
    expect(screen.getByRole('option', { name: /Samira Staff/ })).toBeTruthy()
  })
})

describe('failures', () => {
  it('says Search failed when the staff search fails', async () => {
    serve([], ['staff'])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByText('Search failed. Type again to retry.')).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('Search failed')
    expect(screen.queryByText(/No staff account matches/)).toBeNull()
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('a failed administrator search does not hide the staff rows', async () => {
    serve([STAFF], ['admin'])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByRole('option', { name: /Sam Staff/ })).toBeTruthy()
    expect(screen.getByText('Administrators could not be searched.')).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('1 match')
  })

  it('says Search failed when both searches fail', async () => {
    serve([], ['staff', 'admin'])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByText('Search failed. Type again to retry.')).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('Search failed')
    expect(screen.queryByRole('listbox')).toBeNull()
  })
})

describe('what is listed', () => {
  it('lists staff first, then administrators greyed, and never requesters or service accounts', async () => {
    serve([REQUESTER, SERVICE, DISABLED_STAFF, ADMIN, STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const options = await screen.findAllByRole('option')
    expect(options.map((o) => o.textContent?.split(' ').slice(0, 2).join(' '))).toEqual(['Sam Staff', 'Sam Disabled', 'Sam Admin'])
    expect(screen.queryByText('Sam Requester')).toBeNull()
    expect(screen.queryByText('Sam Service')).toBeNull()
  })

  it('greys a disabled staff member with the reason, and a disabled administrator as an administrator', async () => {
    serve([DISABLED_STAFF, DISABLED_ADMIN])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const staff = await screen.findByRole('option', { name: /Sam Disabled/ })
    expect(within(staff).getByText('Disabled')).toBeTruthy()
    expect(staff.getAttribute('aria-disabled')).toBe('true')
    const locked = screen.getByRole('option', { name: /Sam Locked/ })
    expect(within(locked).getByText(ADMIN_REASON)).toBeTruthy()
    expect(within(locked).queryByText('Disabled')).toBeNull()
  })

  it('shows the signed-in administrator own row as theirs, greyed, not as an administrator', async () => {
    useAuthStore.setState({ user: { id: 'u-admin' } as never })
    serve([ADMIN])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const row = await screen.findByRole('option', { name: /Sam Admin/ })
    expect(within(row).getByText('This is you: leave the box empty for your own key')).toBeTruthy()
    expect(row.textContent).not.toMatch(/Administrator:/)
    expect(row.getAttribute('aria-disabled')).toBe('true')
  })

  it('does not choose a greyed row on click', async () => {
    serve([ADMIN])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await userEvent.click(await screen.findByRole('option', { name: /Sam Admin/ }))
    expect(onChange).not.toHaveBeenCalled()
  })

  it('when only staff are cut: the staff count, and more not shown', async () => {
    serve(staffs(51))
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByText('Showing the first 50 of 51 staff accounts. Keep typing to narrow the search.')).toBeTruthy()
    expect(screen.queryByText(/administrators\./)).toBeNull()
    expect(screen.getAllByRole('option')).toHaveLength(50)
    expect(screen.getByRole('status').textContent).toBe('50 shown, more not shown')
  })

  it('when only administrators are cut: 1 staff and 50 administrators', async () => {
    serve([STAFF, ...admins(50)])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const options = await screen.findAllByRole('option')
    expect(options[0].textContent).toMatch(/Sam Staff/)
    expect(options).toHaveLength(11)
    expect(screen.getByText('Showing the first 10 of 50 administrators.')).toBeTruthy()
    expect(screen.queryByText(/staff accounts/)).toBeNull()
    expect(screen.getByRole('status').textContent).toBe('11 shown, more not shown')
  })

  it('when both are cut: both lines show', async () => {
    serve([...staffs(120), ...admins(30)])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByText('Showing the first 50 of 120 staff accounts. Keep typing to narrow the search.')).toBeTruthy()
    expect(screen.getByText('Showing the first 10 of 30 administrators.')).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('60 shown, more not shown')
  })
})

describe('choosing', () => {
  it('chooses a staff member by click', async () => {
    serve([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await userEvent.click(await screen.findByRole('option', { name: /Sam Staff/ }))
    expect(onChange).toHaveBeenCalledWith(STAFF)
  })

  it('Down and Up move over the choosable rows only, and Enter chooses', async () => {
    serve([STAFF, ADMIN, STAFF2])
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

  it('Home and End move to the first and last choosable row', async () => {
    serve([STAFF, ADMIN, STAFF2])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const first = await screen.findByRole('option', { name: /Sam Staff/ })
    const last = screen.getByRole('option', { name: /Samira Staff/ })
    // End moves only a row that is already active (otherwise it is the caret's).
    await userEvent.keyboard('{ArrowDown}{End}')
    expect(box().getAttribute('aria-activedescendant')).toBe(last.id)
    await userEvent.keyboard('{Home}')
    expect(box().getAttribute('aria-activedescendant')).toBe(first.id)
  })

  it('Enter with nothing active chooses nothing', async () => {
    serve([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.keyboard('{Enter}')
    expect(onChange).not.toHaveBeenCalled()
  })

  it('Up then Enter with only a greyed administrator chooses nothing, and the search still works after', async () => {
    serve([ADMIN])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'hesk')
    await screen.findByRole('option', { name: /Sam Admin/ })
    await userEvent.keyboard('{ArrowUp}{Enter}')
    expect(onChange).not.toHaveBeenCalled()
    expect(box().hasAttribute('aria-activedescendant')).toBe(false)
    expect((box() as HTMLInputElement).value).toBe('hesk')
    expect(screen.getByRole('option', { name: /Sam Admin/ })).toBeTruthy()
  })

  it('does not choose while an IME composition is open', async () => {
    serve([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    fireEvent.keyDown(box(), { key: 'ArrowDown', isComposing: true })
    expect(box().hasAttribute('aria-activedescendant')).toBe(false)
    fireEvent.keyDown(box(), { key: 'ArrowDown' })
    fireEvent.keyDown(box(), { key: 'Enter', isComposing: true })
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.keyDown(box(), { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith(STAFF)
  })

  it('Escape closes the list and keeps the text; Down reopens it; Escape on a closed list clears the text', async () => {
    serve([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(box().getAttribute('aria-expanded')).toBe('false')
    expect((box() as HTMLInputElement).value).toBe('sam')
    expect(onChange).not.toHaveBeenCalled()

    await userEvent.keyboard('{ArrowDown}')
    expect(await screen.findByRole('option', { name: /Sam Staff/ })).toBeTruthy()

    await userEvent.keyboard('{Escape}{Escape}')
    expect((box() as HTMLInputElement).value).toBe('')
  })

  it('Shift+Home with a row active does not move the choice; Home then moves it', async () => {
    serve([STAFF, STAFF2])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const first = await screen.findByRole('option', { name: /Sam Staff/ })
    const second = screen.getByRole('option', { name: /Samira Staff/ })
    await userEvent.keyboard('{ArrowDown}{ArrowDown}')
    expect(box().getAttribute('aria-activedescendant')).toBe(second.id)
    await userEvent.keyboard('{Shift>}{Home}{/Shift}')
    expect(box().getAttribute('aria-activedescendant')).toBe(second.id)
    await userEvent.keyboard('{Home}')
    expect(box().getAttribute('aria-activedescendant')).toBe(first.id)
  })

  it('Home with nothing active does not choose or move the active row', async () => {
    serve([STAFF])
    const onChange = vi.fn()
    renderWithQuery(<OwnerPicker value={null} onChange={onChange} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.keyboard('{Home}')
    expect(box().hasAttribute('aria-activedescendant')).toBe(false)
    expect(onChange).not.toHaveBeenCalled()
  })

  it('one Escape clears a single typed character when no list is showing', async () => {
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 's')
    await userEvent.keyboard('{Escape}')
    expect((box() as HTMLInputElement).value).toBe('')
  })

  it('Tab leaves the box and closes the list', async () => {
    serve([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.tab()
    expect(document.activeElement).not.toBe(box())
    expect(box().getAttribute('aria-expanded')).toBe('false')
  })

  it('a click outside closes the list', async () => {
    serve([STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Staff/ })
    await userEvent.click(document.body)
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('after a choice the Issue for line shows, with focus on Change; Change clears it and focuses the box', async () => {
    serve([STAFF])
    renderWithQuery(<Harness />)
    await userEvent.type(box(), 'sam')
    await userEvent.click(await screen.findByRole('option', { name: /Sam Staff/ }))

    const change = screen.getByRole('button', { name: 'Change' })
    expect(screen.getByText(/Issue for/).parentElement!.textContent).toMatch(/Issue for Sam Staff \(sam@example\.com, staff\)/)
    expect(document.activeElement).toBe(change)

    await userEvent.click(change)
    expect(screen.queryByRole('button', { name: 'Change' })).toBeNull()
    expect(document.activeElement).toBe(box())
    expect((box() as HTMLInputElement).value).toBe('')
  })
})

describe('the combobox pattern', () => {
  it('exposes the input as a combobox that controls a listbox of options', async () => {
    serve([STAFF, STAFF2])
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

  it('announces Searching in a polite live region while the search runs', async () => {
    vi.spyOn(api, 'get').mockImplementation((() => new Promise(() => {})) as never)
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    const live = screen.getByRole('status')
    expect(live.getAttribute('aria-live')).toBe('polite')
    expect(live.className).toContain('sr-only')
    expect(await screen.findByText('Searching...')).toBeTruthy()
    expect(live.textContent).toBe('Searching')
  })

  it('announces the number of matches once both searches have answered', async () => {
    serve([STAFF, ADMIN])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Admin/ })
    expect(screen.getByRole('status').textContent).toBe('2 matches')
  })

  it('says Search failed, not a count, when the staff search fails and the administrators answer', async () => {
    serve([ADMIN], ['staff'])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Admin/ })
    expect(screen.getByRole('status').textContent).toBe('Search failed')
  })

  it('says no staff account matches, and how many administrators are listed, when only greyed rows match', async () => {
    serve([ADMIN])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    await screen.findByRole('option', { name: /Sam Admin/ })
    expect(screen.getByRole('status').textContent).toBe('No staff account matches. 1 administrator listed, none can be chosen.')
  })

  it('announces No matches when neither search finds anyone', async () => {
    serve([])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'hesk')
    await screen.findByText('No staff account matches "hesk".')
    expect(screen.getByRole('status').textContent).toBe('No matches')
  })
})

describe('the reason an administrator is greyed', () => {
  it('is given for an administrator, and the staff rule for a disabled staff member', async () => {
    serve([ADMIN, DISABLED_STAFF])
    renderWithQuery(<OwnerPicker value={null} onChange={vi.fn()} />)
    await userEvent.type(box(), 'sam')
    expect(await screen.findByText(ADMIN_REASON)).toBeTruthy()
    expect(screen.getByText('Disabled')).toBeTruthy()
    expect(screen.queryByText(/Requester|Service account/)).toBeNull()
  })
})
