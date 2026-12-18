import type { ReactElement } from 'react'
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// The five admin pages whose create form sits behind a button in the page
// header (#871). The list comes first; the button opens the form in place with
// focus on its first field; Cancel and Escape close it and discard what was
// typed; a created item closes it and is announced politely; an empty list
// says what the page is for and offers the same button.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { APIKeysPage } from './APIKeysPage'
import { OAuthClientsPage } from './OAuthClientsPage'
import { WebhooksPage } from './WebhooksPage'
import { GroupsPage } from './GroupsPage'
import { CannedResponsesPage } from './CannedResponsesPage'

const SCOPES = [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }]

const KEY = {
  id: 'k-1', name: 'mine', user_id: 'u-1', created_by: 'u-1', owner_name: 'Ada', owner_email: 'ada@example.com',
  scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z', beyond_limit: false,
}
const CLIENT = {
  id: 'c-1', name: 'JIRA sync', client_id: 'cid-1', scopes: ['tickets:read'], user_id: 'u-svc',
  groups: [], created_at: '2026-01-01T00:00:00Z',
}
const GROUP = { id: 'g-1', name: 'Tier 1', description: '', active: true }
const RESPONSE = { id: 'r-1', name: 'Greeting', body: 'Hello', sort_order: 0 }

// Serves one list per path; anything not named is empty.
function serve(lists: Record<string, unknown[]>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/admin/scopes' || url === '/me/api-keys/scopes' ? SCOPES : (lists[url] ?? []),
      headers: { 'x-total-count': '0' },
    })) as never)
}

function refusal(message: string) {
  return new AxiosError('refused', '400', undefined, undefined, {
    status: 400, statusText: '', headers: {}, config: {} as never,
    data: { error: { code: 'bad_request', message } },
  })
}

// The shared contract, once per page. `field` finds the first field of the
// form (focus goes there); `fill` types a valid entry; `post` is the create
// call and `created` the text the polite region announces.
type Case = {
  page: string
  Page: () => ReactElement
  add: string
  heading: string
  field: () => HTMLElement
  fill: () => Promise<void>
  submit: string
  post: string
  created: string
  emptyText: RegExp
  lists: Record<string, unknown[]>
  listed: { url: string; text: string | RegExp }
  // The one-time secret shown after a create, which takes focus when there is one.
  result?: string
}

const cases: Case[] = [
  {
    page: 'API keys',
    Page: APIKeysPage,
    add: 'Add new key',
    heading: 'Create new key',
    field: () => screen.getByPlaceholderText(/key name/i),
    fill: async () => {
      await userEvent.type(screen.getByPlaceholderText(/key name/i), 'ci')
      await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    },
    submit: 'Create',
    post: '/admin/api-keys',
    created: 'Key created',
    emptyText: /No API keys yet/,
    lists: { '/admin/api-keys': [KEY], '/admin/users': [] },
    listed: { url: '/admin/api-keys', text: 'mine' },
    result: 'GHD_secret',
  },
  {
    page: 'OAuth clients',
    Page: OAuthClientsPage,
    add: 'Add new OAuth client',
    heading: 'Create new client',
    field: () => screen.getByPlaceholderText(/client name/i),
    fill: async () => {
      await userEvent.type(screen.getByPlaceholderText(/client name/i), 'CI')
      await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    },
    submit: 'Create',
    post: '/admin/oauth-clients',
    created: 'Client created',
    emptyText: /No OAuth clients yet/,
    lists: { '/admin/oauth-clients': [CLIENT] },
    listed: { url: '/admin/oauth-clients', text: 'JIRA sync' },
    result: 'sec-one-time',
  },
  {
    page: 'webhooks',
    Page: WebhooksPage,
    add: 'Add new webhook',
    heading: 'New webhook',
    field: () => screen.getByLabelText('Webhook URL'),
    fill: async () => {
      await userEvent.type(screen.getByLabelText('Webhook URL'), 'https://example.com/hook')
      await userEvent.click(await screen.findByRole('checkbox', { name: 'ticket.created' }))
    },
    submit: 'Create',
    post: '/admin/webhooks',
    created: 'Webhook created',
    emptyText: /No webhooks yet/,
    lists: {},
    listed: { url: '/admin/webhooks', text: /No webhooks yet/ },
  },
  {
    page: 'groups',
    Page: GroupsPage,
    add: 'Add new group',
    heading: 'New group',
    field: () => screen.getByPlaceholderText(/tier 1 support/i),
    fill: async () => {
      await userEvent.type(screen.getByPlaceholderText(/tier 1 support/i), 'Ops')
    },
    submit: 'Create group',
    post: '/admin/groups',
    created: 'Group created',
    emptyText: /No groups yet/,
    lists: { '/admin/groups': [GROUP] },
    listed: { url: '/admin/groups', text: 'Tier 1' },
  },
  {
    page: 'canned responses',
    Page: CannedResponsesPage,
    add: 'Add new canned response',
    heading: 'Add canned response',
    field: () => screen.getByPlaceholderText(/password reset/i),
    fill: async () => {
      await userEvent.type(screen.getByPlaceholderText(/password reset/i), 'Thanks')
      await userEvent.type(screen.getByPlaceholderText(/reply text staff/i), 'Thank you')
    },
    submit: 'Add',
    post: '/admin/canned-responses',
    created: 'Canned response created',
    emptyText: /No canned responses yet/,
    lists: { '/admin/canned-responses': [RESPONSE] },
    listed: { url: '/admin/canned-responses', text: 'Greeting' },
  },
]

// Create calls answer with what the page shows afterwards.
function answerCreate(post: string) {
  const data: Record<string, unknown> = {
    '/admin/api-keys': { id: 'k-2', name: 'ci', token: 'GHD_secret' },
    '/admin/oauth-clients': { client_id: 'cid-2', client_secret: 'sec-one-time', name: 'CI' },
  }
  return vi.spyOn(api, 'post').mockResolvedValue({ data: data[post] ?? {} } as never)
}

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'ada@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', api_key_max_lifetime_years: -1,
    },
  })
})
afterEach(() => vi.restoreAllMocks())

// The header button that opens a page's create form. Pressing it opens the
// form and its label becomes Cancel, so tests keep the element they found first.
function headerButton(name: string) {
  return screen.getAllByRole('button', { name })[0]
}

async function openForm(name: string) {
  const button = headerButton(name)
  await userEvent.click(button)
  return button
}

// The form's own Cancel, found inside the panel the header button controls.
function panelOf(button: HTMLElement) {
  return document.getElementById(button.getAttribute('aria-controls') ?? '')!
}

describe.each(cases)('$page create form', (c) => {
  it('is collapsed by default: the list shows and the form is not in the page', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    expect(screen.queryByRole('heading', { name: c.heading })).toBeNull()
    expect(screen.queryByText(c.heading)).toBeNull()
    expect(screen.queryByPlaceholderText(/key name|client name|password reset|tier 1 support/i)).toBeNull()
    expect(screen.queryByLabelText('Webhook URL')).toBeNull()
    expect(headerButton(c.add).getAttribute('aria-expanded')).toBe('false')
    expect(headerButton(c.add).textContent).toBe(c.add)
  })

  it('opens in place from the header button, which then reads Cancel; focus goes to the first field', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)

    expect(button.getAttribute('aria-expanded')).toBe('true')
    expect(button.textContent).toBe('Cancel')
    expect(document.getElementById(button.getAttribute('aria-controls')!)?.contains(c.field())).toBe(true)
    await waitFor(() => expect(document.activeElement).toBe(c.field()))
    // One Add button on screen at a time: none while the form is open.
    expect(screen.queryByRole('button', { name: c.add })).toBeNull()
    expect(screen.getByText(c.listed.text)).toBeTruthy()
  })

  it('Cancel on a pristine form closes it at once, and focus goes back to the header button', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)
    await userEvent.click(within(panelOf(button)).getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByText(c.heading)).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(button.getAttribute('aria-expanded')).toBe('false')
    await waitFor(() => expect(document.activeElement).toBe(button))
  })

  it('Cancel on a dirty form asks first; Keep editing keeps the values and puts focus back in the form', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)
    await c.fill()
    await userEvent.click(within(panelOf(button)).getByRole('button', { name: 'Cancel' }))

    const dialog = await screen.findByRole('dialog', { name: 'Discard what you typed?' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep editing' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect((c.field() as HTMLInputElement).value).not.toBe('')
    await waitFor(() => expect(document.activeElement).toBe(c.field()))
    expect(button.getAttribute('aria-expanded')).toBe('true')
  })

  it('Discard on the dirty-form question closes the form, discards what was typed, and returns focus to the header button', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)
    await c.fill()
    await userEvent.click(within(panelOf(button)).getByRole('button', { name: 'Cancel' }))
    const dialog = await screen.findByRole('dialog', { name: 'Discard what you typed?' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Discard' }))

    await waitFor(() => expect(screen.queryByText(c.heading)).toBeNull())
    await waitFor(() => expect(document.activeElement).toBe(button))
    await openForm(c.add)
    expect((c.field() as HTMLInputElement).value).toBe('')
  })

  it('Escape on a pristine form closes it at once', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    await openForm(c.add)
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByText(c.heading)).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('Escape on a dirty form asks first, rather than discarding', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    await openForm(c.add)
    await c.fill()
    await userEvent.keyboard('{Escape}')
    expect(await screen.findByRole('dialog', { name: 'Discard what you typed?' })).toBeTruthy()
    expect((c.field() as HTMLInputElement).value).not.toBe('')
  })

  it('Escape during an IME composition does not close the form', async () => {
    serve(c.lists)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    await openForm(c.add)
    fireEvent.keyDown(c.field(), { key: 'Escape', isComposing: true })
    expect(c.field()).toBeTruthy()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('creating closes and resets the form, announces it, and moves focus to the one-time result or the header button', async () => {
    serve(c.lists)
    const post = answerCreate(c.post)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)
    await c.fill()
    await userEvent.click(screen.getByRole('button', { name: c.submit }))

    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(screen.queryByText(c.heading)).toBeNull())
    const announced = await screen.findByText(c.created)
    expect(announced.closest('[aria-live="polite"]')).toBeTruthy()
    if (c.result) {
      await waitFor(() => expect(document.activeElement?.textContent).toContain(c.result!))
    } else {
      await waitFor(() => expect(document.activeElement).toBe(button))
    }

    await openForm(c.add)
    expect((c.field() as HTMLInputElement).value).toBe('')
  })

  it('an error from the create call keeps the form open with the message', async () => {
    serve(c.lists)
    vi.spyOn(api, 'post').mockRejectedValue(refusal('that name is taken'))
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)
    await c.fill()
    await userEvent.click(screen.getByRole('button', { name: c.submit }))

    expect((await screen.findByRole('alert')).textContent).toMatch(/that name is taken/)
    expect(button.getAttribute('aria-expanded')).toBe('true')
    expect(c.field()).toBeTruthy()
  })

  it('Cancel is disabled while the create is in flight, and Escape does nothing then', async () => {
    serve(c.lists)
    let fail!: (e: unknown) => void
    const post = vi.spyOn(api, 'post').mockReturnValue(new Promise((_, reject) => { fail = reject }) as never)
    renderWithQuery(<c.Page />)
    await screen.findByText(c.listed.text)
    const button = await openForm(c.add)
    await c.fill()
    await userEvent.click(screen.getByRole('button', { name: c.submit }))
    await waitFor(() => expect(post).toHaveBeenCalled())

    expect((button as HTMLButtonElement).disabled).toBe(true)
    expect((within(panelOf(button)).getByRole('button', { name: 'Cancel' }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.keyDown(c.field(), { key: 'Escape' })
    expect(c.field()).toBeTruthy()
    // No discard question either: Escape is ignored while the create is in flight.
    expect(screen.queryByRole('dialog')).toBeNull()

    fail(refusal('late refusal'))
    expect((await screen.findByRole('alert')).textContent).toMatch(/late refusal/)
    expect(c.field()).toBeTruthy()
  })

  it('an empty list says what the page is for and offers the same button, which is not there while the form is open', async () => {
    serve({})
    renderWithQuery(<c.Page />)
    const text = await screen.findByText(c.emptyText)
    // A table's empty row, or the box a list without a table shows instead.
    const cell = (text.closest('td') ?? text.parentElement)!
    expect(within(cell).getByRole('button', { name: c.add })).toBeTruthy()
    await userEvent.click(within(cell).getByRole('button', { name: c.add }))
    expect(screen.queryByRole('button', { name: c.add })).toBeNull()
    expect(c.field()).toBeTruthy()
  })
})

describe('the one-time secret after a create', () => {
  it('API keys: the token banner stays after the form closes, and takes focus', async () => {
    serve(cases[0].lists)
    answerCreate('/admin/api-keys')
    renderWithQuery(<APIKeysPage />)
    await screen.findByText('mine')
    await openForm('Add new key')
    await cases[0].fill()
    await userEvent.click(screen.getByRole('button', { name: 'Create' }))
    expect(await screen.findByText('GHD_secret')).toBeTruthy()
    expect(screen.queryByPlaceholderText(/key name/i)).toBeNull()
    await waitFor(() => expect(document.activeElement?.textContent).toContain('GHD_secret'))
  })

  it('OAuth clients: the client secret banner stays after the form closes, and takes focus', async () => {
    serve(cases[1].lists)
    answerCreate('/admin/oauth-clients')
    renderWithQuery(<OAuthClientsPage />)
    await screen.findByText('JIRA sync')
    await openForm('Add new OAuth client')
    await cases[1].fill()
    await userEvent.click(screen.getByRole('button', { name: 'Create' }))
    expect(await screen.findByText('sec-one-time')).toBeTruthy()
    expect(screen.queryByPlaceholderText(/client name/i)).toBeNull()
    await waitFor(() => expect(document.activeElement?.textContent).toContain('sec-one-time'))
  })
})
