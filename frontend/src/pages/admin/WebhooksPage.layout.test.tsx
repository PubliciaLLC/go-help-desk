import { describe, expect, it, vi, beforeEach } from 'vitest'
import { cleanup, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Message layouts (#697): for a Slack, Teams or Discord hook, which lines each
// event's message carries and in what order. The page keeps no copy of what is
// on offer: it reads GET /admin/webhooks/message-fields.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/webhooks' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

import { WebhooksPage } from './WebhooksPage'

const ORDINARY = [
  'ticket.created', 'ticket.assigned', 'ticket.status_changed', 'ticket.replied', 'ticket.note_added',
  'ticket.resolved', 'ticket.closed', 'ticket.reopened', 'ticket.linked', 'ticket.priority_changed',
  'ticket.classified', 'ticket.unlinked', 'ticket.attachment_added', 'sla.breached', 'sla.at_risk',
]
const OPT_IN = ['ticket.followed', 'ticket.unfollowed']

// The catalogue as the server answers it (handleListMessageFields): status only
// on the status events, reply on created-excluded events up to ticket.replied.
function offeredFor(e: string): string[] {
  const out = ['classification', 'holder', 'priority']
  if (['ticket.status_changed', 'ticket.resolved', 'ticket.closed', 'ticket.reopened'].includes(e)) out.push('status')
  out.push('changes')
  if (['ticket.assigned', 'ticket.status_changed', 'ticket.replied'].includes(e)) out.push('reply')
  return out
}
function defaultFor(format: string, e: string) {
  const lines: string[] = []
  if (e === 'ticket.created' && format !== 'discord') lines.push('classification', 'holder')
  lines.push('changes')
  if (offeredFor(e).includes('reply')) lines.push('reply')
  return { subject: true, lines }
}
const CATALOGUE = {
  fields: [
    { key: 'classification', label: 'Category, type and item' },
    { key: 'holder', label: 'Group and assignee' },
    { key: 'priority', label: 'Priority' },
    { key: 'status', label: 'Status' },
    { key: 'changes', label: 'Other changes' },
    { key: 'reply', label: 'Reply text' },
  ],
  events: Object.fromEntries(
    [...ORDINARY, ...OPT_IN].map((e) => [
      e,
      {
        offered: offeredFor(e),
        defaults: { slack: defaultFor('slack', e), teams: defaultFor('teams', e), discord: defaultFor('discord', e) },
      },
    ]),
  ),
}

function hook(over: Record<string, unknown> = {}) {
  return {
    id: 'wh-1',
    url: 'https://example.com/ingest',
    events: ['ticket.created', 'ticket.replied'],
    enabled: true,
    created_at: '2026-01-02T00:00:00Z',
    payload_format: 'slack',
    message_layouts: {},
    ...over,
  }
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1',
      email: 'admin@example.com',
      display_name: 'Ada Admin',
      role: 'admin',
      mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

// The create form sits behind the header's Add button (#871): open it the way a person would.
async function openCreate() {
  await userEvent.click((await screen.findAllByRole('button', { name: 'Add new webhook' }))[0])
}

async function renderPage(hooks: unknown[]) {
  const get = vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/webhooks') return Promise.resolve({ data: hooks })
    if (url === '/admin/webhooks/message-fields') return Promise.resolve({ data: CATALOGUE })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} } as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} } as any)
  renderWithQuery(<WebhooksPage />)
  await screen.findByRole('heading', { level: 1, name: 'Webhooks' })
  return { get, post, patch }
}

async function openEditor(url = 'https://example.com/ingest') {
  const cell = await screen.findByText(url)
  const r = cell.closest('tr') as HTMLElement
  await userEvent.click(within(r).getByRole('button', { name: 'Edit' }))
  return screen.getByRole('form', { name: 'Edit webhook' })
}

// The "Message layout" fieldset of a form, once the catalogue has loaded.
async function layoutOf(form: HTMLElement) {
  const set = await within(form).findByRole('group', { name: 'Message layout' })
  await within(set).findAllByRole('button', { name: /^(Customise|Reset to default)/ })
  return within(set)
}

describe('Message layout (#697)', () => {
  it('hides the layout for raw and jira and says what it applies to', async () => {
    for (const payload_format of ['raw', 'jira']) {
      vi.restoreAllMocks()
      cleanup()
      const { get } = await renderPage([hook({ payload_format })])
      const form = await openEditor()
      expect(within(form).queryByRole('group', { name: 'Message layout' })).toBeNull()
      expect(within(form).getByText('Message layout applies to Slack, Teams and Discord.')).toBeTruthy()
      // Nothing to show means nothing asked for.
      expect(get).not.toHaveBeenCalledWith('/admin/webhooks/message-fields')
    }
  })

  it('lists only the subscribed events', async () => {
    await renderPage([hook()])
    const layout = await layoutOf(await openEditor())
    expect(layout.getByText('ticket.created')).toBeTruthy()
    expect(layout.getByText('ticket.replied')).toBeTruthy()
    expect(layout.queryByText('ticket.assigned')).toBeNull()
    // Every row starts as the default and offers Customise, not Reset.
    expect(layout.getAllByText('Default')).toHaveLength(2)
    expect(layout.queryByRole('button', { name: /^Reset to default/ })).toBeNull()
  })

  it('expands All events to the ordinary events, and the opt-in events only when named', async () => {
    await renderPage([hook({ events: ['*'] })])
    let layout = await layoutOf(await openEditor())
    for (const e of ORDINARY) expect(layout.getByText(e)).toBeTruthy()
    for (const e of OPT_IN) expect(layout.queryByText(e)).toBeNull()

    vi.restoreAllMocks()
    cleanup()
    await renderPage([hook({ events: ['*', 'ticket.followed'] })])
    layout = await layoutOf(await openEditor())
    expect(layout.getByText('ticket.followed')).toBeTruthy()
    expect(layout.queryByText('ticket.unfollowed')).toBeNull()
  })

  it('prefills the format default when an event is customised', async () => {
    await renderPage([hook({ payload_format: 'slack' })])
    const layout = await layoutOf(await openEditor())
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.created' }))

    const editor = within(screen.getByRole('group', { name: 'Layout for ticket.created' }))
    expect((editor.getByRole('checkbox', { name: 'Subject on the first line' }) as HTMLInputElement).checked).toBe(true)
    const ticked = (name: string) => (editor.getByRole('checkbox', { name }) as HTMLInputElement).checked
    expect(ticked('Category, type and item')).toBe(true)
    expect(ticked('Group and assignee')).toBe(true)
    expect(ticked('Other changes')).toBe(true)
    expect(ticked('Priority')).toBe(false)
    // created offers no reply and no status.
    expect(editor.queryByRole('checkbox', { name: 'Reply text' })).toBeNull()
    expect(editor.queryByRole('checkbox', { name: 'Status' })).toBeNull()
    expect(editor.getByText('Every message starts with the tracking number and what happened, and ends with a link to the ticket.')).toBeTruthy()
    // The row is Custom now, with a Reset in place of Customise.
    expect(layout.getByRole('button', { name: 'Reset to default ticket.created' })).toBeTruthy()
  })

  it('prefills the default of the hook\'s format: Discord has no classification or holder', async () => {
    await renderPage([hook({ payload_format: 'discord' })])
    const layout = await layoutOf(await openEditor())
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.created' }))
    const editor = within(screen.getByRole('group', { name: 'Layout for ticket.created' }))
    expect((editor.getByRole('checkbox', { name: 'Category, type and item' }) as HTMLInputElement).checked).toBe(false)
    expect((editor.getByRole('checkbox', { name: 'Other changes' }) as HTMLInputElement).checked).toBe(true)
  })

  it('moves a ticked line up and down, and a new tick goes last', async () => {
    const { patch } = await renderPage([hook()])
    const form = await openEditor()
    const layout = await layoutOf(form)
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.created' }))
    const editor = within(screen.getByRole('group', { name: 'Layout for ticket.created' }))

    // classification, holder, changes  ->  holder, classification, changes
    await userEvent.click(editor.getByRole('button', { name: 'Move down Category, type and item' }))
    await userEvent.click(editor.getByRole('checkbox', { name: 'Priority' }))
    // holder, classification, changes, priority  ->  holder, classification, priority, changes
    await userEvent.click(editor.getByRole('button', { name: 'Move up Priority' }))

    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toMatchObject({
      message_layouts: { 'ticket.created': { subject: true, lines: ['holder', 'classification', 'priority', 'changes'] } },
    })
  })

  it('cannot move the first line up, the last down, or an unticked line', async () => {
    await renderPage([hook()])
    const layout = await layoutOf(await openEditor())
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.created' }))
    const editor = within(screen.getByRole('group', { name: 'Layout for ticket.created' }))
    expect((editor.getByRole('button', { name: 'Move up Category, type and item' }) as HTMLButtonElement).disabled).toBe(true)
    expect((editor.getByRole('button', { name: 'Move down Other changes' }) as HTMLButtonElement).disabled).toBe(true)
    expect((editor.getByRole('button', { name: 'Move up Priority' }) as HTMLButtonElement).disabled).toBe(true)
    expect((editor.getByRole('button', { name: 'Move down Priority' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('unticking Subject on the first line and every line is saved as a subject-less empty layout', async () => {
    const { patch } = await renderPage([hook()])
    const form = await openEditor()
    const layout = await layoutOf(form)
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.replied' }))
    const editor = within(screen.getByRole('group', { name: 'Layout for ticket.replied' }))
    await userEvent.click(editor.getByRole('checkbox', { name: 'Subject on the first line' }))
    await userEvent.click(editor.getByRole('checkbox', { name: 'Other changes' }))
    await userEvent.click(editor.getByRole('checkbox', { name: 'Reply text' }))
    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toMatchObject({ message_layouts: { 'ticket.replied': { subject: false, lines: [] } } })
  })

  it('reset removes the event\'s key, and clearing the last custom layout still sends the empty map', async () => {
    const { patch } = await renderPage([
      hook({ message_layouts: { 'ticket.created': { subject: false, lines: ['priority'] } } }),
    ])
    const form = await openEditor()
    const layout = await layoutOf(form)
    expect(layout.getByText('Custom')).toBeTruthy()
    await userEvent.click(layout.getByRole('button', { name: 'Reset to default ticket.created' }))
    expect(screen.queryByRole('group', { name: 'Layout for ticket.created' })).toBeNull()
    expect(layout.getAllByText('Default')).toHaveLength(2)

    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    // {} (not absent): the server keeps what is not sent.
    expect(patch.mock.calls[0][1]).toHaveProperty('message_layouts', {})
  })

  it('sends the whole map, including a layout for an event the hook does not list', async () => {
    const { patch } = await renderPage([
      hook({
        message_layouts: {
          'ticket.assigned': { subject: true, lines: ['holder'] },
          'ticket.created': { subject: true, lines: ['changes'] },
        },
      }),
    ])
    const form = await openEditor()
    const layout = await layoutOf(form)
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.replied' }))
    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    const sent = patch.mock.calls[0][1] as { message_layouts: Record<string, unknown> }
    expect(Object.keys(sent.message_layouts).sort()).toEqual(['ticket.assigned', 'ticket.created', 'ticket.replied'])
    expect(sent.message_layouts['ticket.assigned']).toEqual({ subject: true, lines: ['holder'] })
  })

  it('sends no message_layouts for a hook that has none and was not touched', async () => {
    const { patch } = await renderPage([hook()])
    const form = await openEditor()
    await layoutOf(form)
    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).not.toHaveProperty('message_layouts')
  })

  it('sends the layouts on create', async () => {
    const { post } = await renderPage([])
    await openCreate()
    const form = screen.getByRole('form', { name: 'New webhook' })
    await userEvent.selectOptions(within(form).getByLabelText('Payload format'), 'teams')
    await userEvent.type(within(form).getByLabelText('Webhook URL'), 'https://example.com/new')
    await userEvent.click(within(form).getByRole('checkbox', { name: 'ticket.created' }))
    const layout = await layoutOf(form)
    await userEvent.click(layout.getByRole('button', { name: 'Customise ticket.created' }))
    await userEvent.click(within(form).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0][1]).toMatchObject({
      payload_format: 'teams',
      message_layouts: { 'ticket.created': { subject: true, lines: ['classification', 'holder', 'changes'] } },
    })
  })

  it('keeps the layouts when the format is switched away and back', async () => {
    const { patch } = await renderPage([
      hook({ message_layouts: { 'ticket.created': { subject: true, lines: ['priority'] } } }),
    ])
    const form = await openEditor()
    await userEvent.selectOptions(within(form).getByLabelText('Payload format'), 'raw')
    expect(within(form).queryByRole('group', { name: 'Message layout' })).toBeNull()
    await userEvent.selectOptions(within(form).getByLabelText('Payload format'), 'teams')
    const layout = await layoutOf(form)
    expect(layout.getByText('Custom')).toBeTruthy()
    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toMatchObject({
      payload_format: 'teams',
      message_layouts: { 'ticket.created': { subject: true, lines: ['priority'] } },
    })
  })

  it('shows the custom layout count in the list', async () => {
    await renderPage([
      hook({ id: 'a', url: 'https://a.example.com/x', message_layouts: { 'ticket.created': { subject: true, lines: [] }, 'ticket.replied': { subject: true, lines: [] } } }),
      hook({ id: 'b', url: 'https://b.example.com/x', payload_format: 'teams', message_layouts: { 'ticket.created': { subject: true, lines: [] } } }),
      hook({ id: 'c', url: 'https://c.example.com/x', payload_format: 'discord' }),
      // Inert for raw: nothing to announce.
      hook({ id: 'd', url: 'https://d.example.com/x', payload_format: 'raw', message_layouts: { 'ticket.created': { subject: true, lines: [] } } }),
    ])
    const row = async (url: string) => (await screen.findByText(url)).closest('tr') as HTMLElement
    expect(within(await row('https://a.example.com/x')).getByText('2 custom layouts')).toBeTruthy()
    expect(within(await row('https://b.example.com/x')).getByText('1 custom layout')).toBeTruthy()
    expect(within(await row('https://c.example.com/x')).queryByText(/custom layout/)).toBeNull()
    expect(within(await row('https://d.example.com/x')).queryByText(/custom layout/)).toBeNull()
  })

  it('is keyboard operable and has no axe violations with an editor open', async () => {
    await renderPage([hook()])
    const form = await openEditor()
    const layout = await layoutOf(form)
    // Customise is a native button: it takes focus and Enter opens the editor.
    const customise = layout.getByRole('button', { name: 'Customise ticket.created' })
    customise.focus()
    expect(document.activeElement).toBe(customise)
    await userEvent.keyboard('{Enter}')
    expect(screen.getByRole('group', { name: 'Layout for ticket.created' })).toBeTruthy()

    const result = await axe.run(form)
    expect(result.violations).toEqual([])
  })
})
