import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// The admin user page: a failed read says so and can be retried, unsaved
// profile edits survive the user being read again, and every field has a name.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users/u-2' } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: 'u-2' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { UserDetailPage } from './UserDetailPage'

const group = { id: 'g-1', name: 'Networking', description: '' }
let user: Record<string, unknown>
let failUser: boolean

beforeEach(() => {
  vi.restoreAllMocks()
  failUser = false
  user = {
    id: 'u-2', email: 'someone@example.com', display_name: 'Someone', role: 'staff', disabled: false,
    mfa_enabled: false, passkey_count: 0, has_password: true, auth_type: 'local', groups: [],
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
  }
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/users/u-2') {
      return failUser
        ? Promise.reject({ isAxiosError: true, response: { status: 404, data: { error: { code: 'not_found', message: 'user not found' } } } })
        : Promise.resolve({ data: user })
    }
    if (url === '/admin/groups') return Promise.resolve({ data: [group] })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

describe('Admin user page', () => {
  it('shows an error and a retry when the user cannot be read', async () => {
    failUser = true
    renderWithQuery(<UserDetailPage />)

    expect((await screen.findByRole('alert')).textContent).toContain('user not found')
    failUser = false
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByDisplayValue('Someone')).toBeTruthy()
  })

  it('labels every field', async () => {
    renderWithQuery(<UserDetailPage />)

    expect(await screen.findByLabelText('Display name')).toHaveProperty('value', 'Someone')
    expect(screen.getByLabelText('Email address')).toHaveProperty('value', 'someone@example.com')
    expect(screen.getByLabelText('Role')).toHaveProperty('value', 'staff')
    expect(await screen.findByRole('combobox', { name: 'Add to group' })).toBeTruthy()
  })

  it('keeps unsaved profile edits when a group is added', async () => {
    vi.spyOn(api, 'post').mockImplementation((() => {
      user = { ...user, groups: [group] }
      return Promise.resolve({ data: undefined })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    renderWithQuery(<UserDetailPage />)

    const name = await screen.findByLabelText('Display name')
    await userEvent.clear(name)
    await userEvent.type(name, 'Unsaved name')
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Add to group' }), 'g-1')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))

    // The user has been read again once the group is listed.
    expect(await screen.findByRole('button', { name: 'Remove' })).toBeTruthy()
    expect(screen.getByLabelText('Display name')).toHaveProperty('value', 'Unsaved name')
  })

  // The server trims and lowercases what it saves; the form shows what was saved.
  it('shows the saved values after a save', async () => {
    vi.spyOn(api, 'patch').mockImplementation((() => {
      user = { ...user, email: 'new@example.com' }
      return Promise.resolve({ data: user })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    renderWithQuery(<UserDetailPage />)

    const email = await screen.findByLabelText('Email address')
    await userEvent.clear(email)
    await userEvent.type(email, 'New@Example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Save profile' }))

    await waitFor(() => expect(screen.getByLabelText('Email address')).toHaveProperty('value', 'new@example.com'))
  })

  // Sending a field nobody typed in would put back what another administrator
  // changed while the page was open.
  it('sends only the edited fields, and the others follow a re-read', async () => {
    const patch = vi.spyOn(api, 'patch').mockImplementation((() => {
      user = { ...user, display_name: 'New name' }
      return Promise.resolve({ data: user })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    const { queryClient } = renderWithQuery(<UserDetailPage />)

    const name = await screen.findByLabelText('Display name')
    await userEvent.clear(name)
    await userEvent.type(name, 'New name')

    user = { ...user, role: 'admin', email: 'changed@example.com' }
    await queryClient.invalidateQueries({ queryKey: ['admin', 'users', 'u-2'] })
    await waitFor(() => expect(screen.getByLabelText('Role')).toHaveProperty('value', 'admin'))
    expect(screen.getByLabelText('Email address')).toHaveProperty('value', 'changed@example.com')

    await userEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toStrictEqual({ display_name: 'New name' })
  })
})
