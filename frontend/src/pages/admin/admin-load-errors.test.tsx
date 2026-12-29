import type { ReactElement } from 'react'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// A failed read must never look like an empty list: each admin list page says
// that the load failed, and keeps its "nothing here" text to itself.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin' } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { APIKeysPage } from './APIKeysPage'
import { CannedResponsesPage } from './CannedResponsesPage'
import { GroupsPage } from './GroupsPage'
import { OAuthClientsPage } from './OAuthClientsPage'
import { RolesPage } from './RolesPage'
import { RoutingPage } from './RoutingPage'
import { TagsPage } from './TagsPage'
import { UsersPage } from './UsersPage'

const failure = () =>
  new AxiosError('failed', 'ERR_BAD_RESPONSE', undefined, undefined, {
    status: 500, statusText: '', headers: {}, config: {} as never,
    data: { error: { code: 'internal', message: 'the database is away' } },
  })

// Fails the named paths; every other read answers with `lists`, or empty.
function serve(failing: string[], lists: Record<string, unknown> = {}) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    failing.includes(url)
      ? Promise.reject(failure())
      : Promise.resolve({ data: lists[url] ?? [], headers: { 'x-total-count': '0' } })) as never)
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-admin', email: 'admin@example.com', display_name: 'Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

type Case = [string, () => ReactElement, string, string, RegExp]
const PAGES: Case[] = [
  ['Groups', GroupsPage, '/admin/groups', 'groups', /No groups yet/],
  ['Users', UsersPage, '/admin/users', 'users', /No users found/],
  ['API Keys', APIKeysPage, '/admin/api-keys', 'API keys', /No API keys yet/],
  ['OAuth Clients', OAuthClientsPage, '/admin/oauth-clients', 'OAuth clients', /No OAuth clients yet/],
  ['Tags', TagsPage, '/admin/tags', 'tags', /No tags yet/],
  ['Canned Responses', CannedResponsesPage, '/admin/canned-responses', 'canned responses', /No canned responses yet/],
  ['Roles', RolesPage, '/admin/users', 'users', /No admins/],
]

describe.each(PAGES)('%s', (_name, Page, path, what, empty) => {
  it('says the load failed instead of saying there is nothing', async () => {
    serve([path])
    renderWithQuery(<Page />)
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain(`Could not load ${what}. the database is away`)
    expect(screen.queryByText(empty)).toBeNull()
  })
})

describe('Routing', () => {
  it.each(['/admin/settings', '/admin/groups', '/staff'])('offers no Save when %s cannot be read', async (path) => {
    serve([path], { '/admin/settings': {} })
    renderWithQuery(<RoutingPage />)
    expect((await screen.findByRole('alert')).textContent).toContain('the database is away')
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
  })

  it('points at the Categories page, where a group scope is set', async () => {
    serve([], { '/admin/settings': {} })
    renderWithQuery(<RoutingPage />)
    expect(await screen.findByText(/set on the Categories page/)).toBeTruthy()
  })
})

describe('the Groups members panel', () => {
  it('does not say a group has no members when the read failed', async () => {
    serve(['/admin/groups/g-1/members'], {
      '/admin/groups': [{ id: 'g-1', name: 'Tier 1', description: '', active: true }],
    })
    renderWithQuery(<GroupsPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Members' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Could not load members')
    expect(screen.queryByText('No members yet.')).toBeNull()
  })
})

describe('Tags: a refused change', () => {
  const TAG = { id: 't-1', name: 'vpn', created_at: '2026-01-01T00:00:00Z' }

  it('shows a failed deactivate in the dialog, and forgets it when the dialog closes', async () => {
    serve([], { '/admin/tags': [TAG] })
    vi.spyOn(api, 'delete').mockRejectedValue(failure())
    renderWithQuery(<TagsPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Deactivate' }))
    await userEvent.click(screen.getByRole('button', { name: 'Deactivate' }))
    expect((await screen.findByRole('alert')).textContent).toBe('the database is away')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await userEvent.click(screen.getByRole('button', { name: 'Deactivate' }))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('shows a failed restore', async () => {
    serve([], { '/admin/tags': [{ ...TAG, deleted_at: '2026-02-01T00:00:00Z' }] })
    vi.spyOn(api, 'post').mockRejectedValue(failure())
    renderWithQuery(<TagsPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Restore' }))
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('the database is away'))
  })
})

describe('Canned responses', () => {
  it('says under the Body field that Markdown applies on insert', async () => {
    serve([])
    renderWithQuery(<CannedResponsesPage />)
    await userEvent.click((await screen.findAllByRole('button', { name: 'Add new canned response' }))[0])
    expect(screen.getByText('Markdown in the text is applied when it is inserted.')).toBeTruthy()
  })
})
