import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { UsersPage } from './UsersPage'
import { UserDetailPage } from './UserDetailPage'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users' } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: 'u-2' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

const stamp = { created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }
const group = { id: 'g-1', name: 'Networking', description: '' }
const person = {
  id: 'u-2', email: 'someone@example.com', display_name: 'Someone', role: 'staff', disabled: false,
  mfa_enabled: false, passkey_count: 0, has_password: true, auth_type: 'local', groups: [] as unknown[], ...stamp,
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: { id: 'u-1', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true, ...stamp },
  })
})

describe('creating a user', () => {
  it('sends what was typed and shows the new account', async () => {
    let rows: unknown[] = []
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === '/admin/users') return Promise.resolve({ data: rows, headers: { 'x-total-count': String(rows.length) } })
      return Promise.resolve({ data: url === '/site' ? {} : [] })
    }) as never)
    const post = vi.spyOn(api, 'post').mockImplementation(((_url: string, body: object) => {
      rows = [{ ...person, ...body, password: undefined }]
      return Promise.resolve({ data: rows[0] })
    }) as never)
    renderWithQuery(<UsersPage />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add User' }))
    await userEvent.type(screen.getByLabelText('Email'), 'new.person@example.com')
    // Display name and Role have no accessible name: found beside their labels.
    const control = (label: string, tag: string) =>
      screen.getByText(label, { selector: 'label' }).parentElement!.querySelector(tag)!
    await userEvent.type(control('Display name', 'input'), 'New Person')
    await userEvent.selectOptions(control('Role', 'select'), 'staff')
    await userEvent.type(screen.getByLabelText('Password'), 'a-long-enough-password')
    await userEvent.click(screen.getByRole('button', { name: 'Create' }))

    expect(post).toHaveBeenCalledWith('/admin/users', {
      email: 'new.person@example.com',
      display_name: 'New Person',
      role: 'staff',
      password: 'a-long-enough-password',
    })
    expect(await screen.findByText('New Person')).toBeTruthy()
    expect(screen.queryByText('New user')).toBeNull()
  })
})

describe('groups on the user page', () => {
  it('adds the chosen group, then removes it', async () => {
    let user = { ...person }
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === '/admin/users/u-2') return Promise.resolve({ data: user })
      if (url === '/admin/groups') return Promise.resolve({ data: [group] })
      return Promise.resolve({ data: url === '/site' ? {} : [] })
    }) as never)
    const post = vi.spyOn(api, 'post').mockImplementation((() => {
      user = { ...user, groups: [group] }
      return Promise.resolve({ data: undefined })
    }) as never)
    const del = vi.spyOn(api, 'delete').mockImplementation((() => {
      user = { ...user, groups: [] }
      return Promise.resolve({ data: undefined })
    }) as never)
    renderWithQuery(<UserDetailPage />)

    expect(await screen.findByText('Not a member of any groups.')).toBeTruthy()
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Add to group' }), 'g-1')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(post.mock.calls[0]).toEqual(['/admin/groups/g-1/members', { user_id: 'u-2' }])

    await userEvent.click(await screen.findByRole('button', { name: 'Remove' }))
    expect(del.mock.calls[0][0]).toBe('/admin/groups/g-1/members/u-2')
    await waitFor(() => expect(screen.getByText('Not a member of any groups.')).toBeTruthy())
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
