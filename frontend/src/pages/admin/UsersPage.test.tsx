import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// #449: Admin -> Users showed the newest 200 accounts and nothing else. The
// page now asks the server for 50 at a time, with a name-or-email search and a
// role filter.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users' } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { UsersPage } from './UsersPage'

function account(n: number) {
  return {
    id: `u-${n}`,
    email: `person${n}@example.com`,
    display_name: `Person ${n}`,
    role: 'user',
    disabled: false,
    auth_type: 'local',
    mfa_enabled: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  }
}

/** The server: 120 accounts, paged by page/per_page, total in X-Total-Count. */
function mockServer(total = 120) {
  const get = vi.spyOn(api, 'get').mockImplementation(((url: string, config?: { params?: Record<string, unknown> }) => {
    if (url === '/admin/users') {
      const p = config?.params ?? {}
      const page = Number(p.page)
      const perPage = Number(p.per_page)
      const from = (page - 1) * perPage
      const rows = Array.from({ length: Math.max(0, Math.min(perPage, total - from)) }, (_, i) => account(from + i + 1))
      return Promise.resolve({ data: rows, headers: { 'x-total-count': String(total) } })
    }
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  return get
}

function lastUsersParams(get: ReturnType<typeof mockServer>) {
  const calls = get.mock.calls.filter((c) => c[0] === '/admin/users')
  return calls[calls.length - 1][1]?.params as Record<string, unknown>
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-admin',
      email: 'admin@example.com',
      display_name: 'An Admin',
      role: 'admin',
      mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

describe('the users list', () => {
  it('asks for the first page of 50 and says how many there are', async () => {
    const get = mockServer()
    renderWithQuery(<UsersPage />)

    expect(await screen.findByText('Person 1')).toBeTruthy()
    expect(screen.getByText('Person 50')).toBeTruthy()
    expect(screen.queryByText('Person 51')).toBeNull()
    expect(lastUsersParams(get)).toMatchObject({ page: 1, per_page: 50 })
    expect(screen.getByText('Showing 1-50 of 120')).toBeTruthy()
  })

  it('pages forward and back, and stops at the ends', async () => {
    const get = mockServer()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')

    const prev = screen.getByRole('button', { name: 'Previous' }) as HTMLButtonElement
    const next = screen.getByRole('button', { name: 'Next' }) as HTMLButtonElement
    expect(prev.disabled).toBe(true)

    await user.click(next)
    expect(await screen.findByText('Person 51')).toBeTruthy()
    expect(lastUsersParams(get)).toMatchObject({ page: 2 })
    expect(screen.getByText('Showing 51-100 of 120')).toBeTruthy()

    await user.click(next)
    expect(await screen.findByText('Person 101')).toBeTruthy()
    expect(screen.getByText('Showing 101-120 of 120')).toBeTruthy()
    expect((screen.getByRole('button', { name: 'Next' }) as HTMLButtonElement).disabled).toBe(true)

    await user.click(screen.getByRole('button', { name: 'Previous' }))
    expect(await screen.findByText('Person 51')).toBeTruthy()
  })

  it('searches by name or email and goes back to page 1', async () => {
    const get = mockServer()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await screen.findByText('Person 51')

    await user.type(screen.getByRole('searchbox', { name: 'Search users' }), 'grace{enter}')

    await waitFor(() => expect(lastUsersParams(get)).toMatchObject({ page: 1, q: 'grace' }))
  })

  it('filters by role and goes back to page 1', async () => {
    const get = mockServer()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await screen.findByText('Person 51')

    await user.selectOptions(screen.getByRole('combobox', { name: 'Filter by role' }), 'staff')

    await waitFor(() => expect(lastUsersParams(get)).toMatchObject({ page: 1, role: 'staff' }))
  })

  it('sends no q or role until the admin sets them', async () => {
    const get = mockServer()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    const p = lastUsersParams(get)
    expect(p).not.toHaveProperty('q')
    expect(p).not.toHaveProperty('role')
  })

  it('says so when nothing matches', async () => {
    mockServer(0)
    renderWithQuery(<UsersPage />)
    expect(await screen.findByText('No users found.')).toBeTruthy()
    expect(screen.queryByText(/Showing/)).toBeNull()
  })
})

// An administrator exempted from the allowed-domain list is badged in the list,
// so the exemptions can be reviewed at a glance; nobody else carries the badge.
describe('Domain exempt badge', () => {
  it('appears for domain_exempt rows only', async () => {
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === '/admin/users') {
        return Promise.resolve({
          data: [
            { ...account(1), role: 'admin', display_name: 'Exempt Admin', domain_exempt: true },
            { ...account(2), role: 'admin', display_name: 'Plain Admin', domain_exempt: false },
            { ...account(3), display_name: 'Ordinary Person', domain_exempt: false },
          ],
          headers: { 'x-total-count': '3' },
        })
      }
      if (url === '/site') return Promise.resolve({ data: {} })
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    renderWithQuery(<UsersPage />)
    await screen.findByText('Exempt Admin')
    expect(screen.getAllByText('Domain exempt')).toHaveLength(1)
    const row = screen.getByText('Exempt Admin').closest('tr')!
    expect(row.textContent).toContain('Domain exempt')
  })
})

// #877: "Show disabled users" is off by default and asks the server for enabled
// accounts only. The directory here filters the way the server does (q, role,
// disabled) so the counts and the hint come from the same rules.

function directoryAccount(n: number, extra: Partial<ReturnType<typeof account>> & { service_account?: boolean } = {}) {
  return { ...account(n), service_account: false, ...extra }
}

/** One disabled account, "Gone Person", first (newest), then sixty enabled people. */
const DIRECTORY = [
  directoryAccount(61, { id: 'u-gone', display_name: 'Gone Person', email: 'gone@example.com', disabled: true }),
  ...Array.from({ length: 60 }, (_, i) => directoryAccount(i + 1)),
]

function mockDirectory(rows = DIRECTORY) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string, config?: { params?: Record<string, unknown> }) => {
    if (url === '/admin/users') {
      const p = config?.params ?? {}
      const q = String(p.q ?? '').toLowerCase()
      const filtered = rows.filter((u) => {
        if (q && !`${u.display_name} ${u.email}`.toLowerCase().includes(q)) return false
        if (p.role && u.role !== p.role) return false
        if (p.disabled === false && u.disabled) return false
        if (p.disabled === true && !u.disabled) return false
        if (p.service_account === true && !u.service_account) return false
        if (p.service_account === false && u.service_account) return false
        return true
      })
      const page = Number(p.page)
      const perPage = Number(p.per_page)
      const from = (page - 1) * perPage
      return Promise.resolve({
        data: filtered.slice(from, from + perPage),
        headers: { 'x-total-count': String(filtered.length) },
      })
    }
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

function usersCalls(get: ReturnType<typeof mockDirectory>) {
  return get.mock.calls.filter((c) => c[0] === '/admin/users').map((c) => c[1]?.params as Record<string, unknown>)
}

describe('the show disabled users toggle', () => {
  beforeEach(() => {
    sessionStorage.clear()
  })

  it('is off by default, hides disabled accounts and asks for disabled=false', async () => {
    const get = mockDirectory()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')

    const toggle = screen.getByRole('checkbox', { name: 'Show disabled users' }) as HTMLInputElement
    expect(toggle.checked).toBe(false)
    expect(screen.queryByText('Gone Person')).toBeNull()
    expect(lastUsersParams(get)).toMatchObject({ disabled: false })
    expect(screen.getByText('Showing 1-50 of 60')).toBeTruthy()
  })

  it('when on, lists disabled accounts with their badge and sends no disabled parameter', async () => {
    const get = mockDirectory()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')

    await user.click(screen.getByRole('checkbox', { name: 'Show disabled users' }))

    expect(await screen.findByText('Gone Person')).toBeTruthy()
    expect(screen.getByText('Disabled')).toBeTruthy()
    expect(lastUsersParams(get)).not.toHaveProperty('disabled')
    expect(screen.getByText('Showing 1-50 of 61')).toBeTruthy()
  })

  it('goes back to page 1 when it changes', async () => {
    const get = mockDirectory()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    await user.click(screen.getByRole('button', { name: 'Next' }))
    await screen.findByText('Person 51')
    expect(lastUsersParams(get)).toMatchObject({ page: 2 })

    await user.click(screen.getByRole('checkbox', { name: 'Show disabled users' }))

    await waitFor(() => expect(lastUsersParams(get)).toMatchObject({ page: 1 }))
    expect(lastUsersParams(get)).not.toHaveProperty('disabled')
  })

  it('composes with the search: a search that matches only a disabled account is empty until the toggle is on', async () => {
    mockDirectory()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')

    await user.type(screen.getByRole('searchbox', { name: 'Search users' }), 'gone{enter}')
    expect(await screen.findByText('No users found.')).toBeTruthy()
    expect(screen.getByText('1 disabled account matches. Turn on Show disabled users.')).toBeTruthy()

    await user.click(screen.getByRole('checkbox', { name: 'Show disabled users' }))
    expect(await screen.findByText('Gone Person')).toBeTruthy()
    expect(screen.queryByText(/disabled account matches/)).toBeNull()
  })

  it('says how many disabled accounts a role filter hides, using the same search', async () => {
    const rows = [
      ...DIRECTORY,
      directoryAccount(62, { id: 'u-gone2', display_name: 'Gone Staff', email: 'gs@example.com', role: 'staff', disabled: true }),
      directoryAccount(63, { id: 'u-gone3', display_name: 'Gone Two', email: 'g2@example.com', role: 'staff', disabled: true }),
    ]
    const get = mockDirectory(rows)
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')

    await user.selectOptions(screen.getByRole('combobox', { name: 'Filter by role' }), 'staff')

    expect(await screen.findByText('2 disabled accounts match. Turn on Show disabled users.')).toBeTruthy()
    const hint = usersCalls(get).filter((p) => p.disabled === true)
    expect(hint.length).toBeGreaterThan(0)
    expect(hint[hint.length - 1]).toMatchObject({ page: 1, per_page: 1, role: 'staff', disabled: true })
  })

  it('gives no hint when nothing is searched, and asks for no count', async () => {
    const get = mockDirectory([directoryAccount(1, { role: 'user' })])
    renderWithQuery(<UsersPage />)
    expect(await screen.findByText('Person 1')).toBeTruthy()
    expect(screen.queryByText(/disabled account/)).toBeNull()
    expect(usersCalls(get).some((p) => p.disabled === true)).toBe(false)
  })

  it('asks for the disabled count and gives no hint when the search matches no disabled account either', async () => {
    const get = mockDirectory()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    await user.type(screen.getByRole('searchbox', { name: 'Search users' }), 'nobody-here{enter}')
    expect(await screen.findByText('No users found.')).toBeTruthy()
    await waitFor(() => {
      const hint = usersCalls(get).filter((p) => p.disabled === true)
      expect(hint[hint.length - 1]).toMatchObject({ q: 'nobody-here', per_page: 1, disabled: true })
    })
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe(''))
    expect(screen.queryByText(/disabled account/)).toBeNull()
  })

  it('announces the hint in a polite live region that is there before the text arrives', async () => {
    mockDirectory()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    const status = screen.getByRole('status')
    expect(status.getAttribute('aria-live')).toBe('polite')
    expect(status.textContent).toBe('')

    await user.type(screen.getByRole('searchbox', { name: 'Search users' }), 'gone{enter}')
    await waitFor(() => expect(status.textContent).toBe('1 disabled account matches. Turn on Show disabled users.'))
  })

  it('hints when the account filter alone empties the list: every service account is disabled', async () => {
    mockDirectory([
      directoryAccount(1),
      directoryAccount(2, { id: 'u-bot', display_name: 'Nagios Bot', email: 'nagios@example.com', service_account: true, disabled: true }),
    ])
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')

    await user.selectOptions(screen.getByRole('combobox', { name: 'Show' }), 'service')

    expect(await screen.findByText('No users found.')).toBeTruthy()
    expect(await screen.findByText('1 disabled account matches. Turn on Show disabled users.')).toBeTruthy()
  })

  it('a disabled account is greyed by its name, and an enabled one is not', async () => {
    mockDirectory()
    const user = userEvent.setup()
    renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    await user.click(screen.getByRole('checkbox', { name: 'Show disabled users' }))

    const gone = await screen.findByText('Gone Person')
    const person = screen.getByText('Person 1')
    expect(gone.className).toContain('text-fg-muted')
    expect(person.className).not.toContain('text-fg-muted')
  })

  it('keeps its state for the tab: a remount starts where the last visit left it', async () => {
    mockDirectory()
    const user = userEvent.setup()
    const first = renderWithQuery(<UsersPage />)
    await screen.findByText('Person 1')
    await user.click(screen.getByRole('checkbox', { name: 'Show disabled users' }))
    expect(await screen.findByText('Gone Person')).toBeTruthy()
    first.unmount()

    renderWithQuery(<UsersPage />)
    await screen.findByText('Gone Person')
    expect((screen.getByRole('checkbox', { name: 'Show disabled users' }) as HTMLInputElement).checked).toBe(true)
  })
})

// #870: a saved login filled into the new user's password would be set as that
// person's password.
describe('the new user form', () => {
  it('its password is new-password and hidden from password managers', async () => {
    mockServer()
    renderWithQuery(<UsersPage />)
    await userEvent.click(await screen.findByRole('button', { name: /add user/i }))
    const pw = screen.getByLabelText('Password')
    expect(pw.getAttribute('type')).toBe('password')
    expect(pw.getAttribute('autocomplete')).toBe('new-password')
    expect(pw.hasAttribute('data-1p-ignore')).toBe(true)
    expect(pw.getAttribute('data-lpignore')).toBe('true')
    expect(pw.getAttribute('data-bwignore')).toBe('true')
    expect(pw.getAttribute('data-form-type')).toBe('other')
  })

  // The email sits directly above the password: email plus new-password looks
  // like a sign-up form, and a manager may offer to save the new person's
  // credentials as the admin's login.
  it('its email is not offered as a saved login', async () => {
    mockServer()
    renderWithQuery(<UsersPage />)
    await userEvent.click(await screen.findByRole('button', { name: /add user/i }))
    const email = screen.getByLabelText('Email')
    expect(email.getAttribute('type')).toBe('email')
    expect(email.getAttribute('autocomplete')).toBe('off')
    expect(email.hasAttribute('data-1p-ignore')).toBe(true)
    expect(email.getAttribute('data-lpignore')).toBe('true')
    expect(email.getAttribute('data-bwignore')).toBe('true')
    expect(email.getAttribute('data-form-type')).toBe('other')
  })
})

describe('importing', () => {
  it('offers Import users beside Add User (#876)', () => {
    mockServer()
    renderWithQuery(<UsersPage />)
    expect(screen.getByRole('button', { name: 'Import users' })).toBeTruthy()
  })
})
