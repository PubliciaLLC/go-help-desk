import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { AdminConnectionView } from '@/api/types'

// The card on its own; admin-user-connections.test.tsx drives it through the
// user page.

vi.mock('@tanstack/react-router', () => ({
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, search, children, ...rest }: any) => <a href={`${to}?${new URLSearchParams(search)}`} {...rest}>{children}</a>,
}))

import { UserConnectionsCard } from './UserConnectionsCard'

const USER = '33333333-3333-4333-8333-333333333333'
const G1 = '11111111-1111-4111-8111-111111111111'

const row: AdminConnectionView = {
  id: G1, client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' }, scopes: ['tickets:read', 'tickets:write'],
  created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
  app_id: '44444444-4444-4444-8444-444444444444', software_id: null, software_version: null,
}

afterEach(() => vi.restoreAllMocks())

describe('UserConnectionsCard', () => {
  it('reads the person under their own id and shows what it finds', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [row] } as never)
    renderWithQuery(<UserConnectionsCard userId={USER} name="Someone" />)
    expect(await screen.findByText('Claude')).toBeTruthy()
    expect(get).toHaveBeenCalledWith(`/admin/users/${USER}/connections`)
    expect(screen.getByText('Read and write', { exact: false })).toBeTruthy()
    expect(screen.queryByText(/Software/)).toBeNull()
  })

  it('names the person in the question, and ends one connection by its id', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [row] } as never)
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<UserConnectionsCard userId={USER} name="Someone" />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect Claude' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog.textContent).toContain('for Someone')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith(`/admin/users/${USER}/connections/${G1}`))
  })

  it('says a list that cannot be read', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'Not today.' } } },
    }))
    renderWithQuery(<UserConnectionsCard userId={USER} name="Someone" />)
    expect((await screen.findByRole('alert')).textContent).toBe('Not today.')
  })
})
