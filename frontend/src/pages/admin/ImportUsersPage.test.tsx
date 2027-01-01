import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { reauth } from '@/lib/reauth'
import { useAuthStore } from '@/store/auth'

// #876: Admin -> Users -> Import users. The server is faked at the axios
// adapter, so the real client (and its step-up retry) runs.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users/import' } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
const saver = vi.hoisted(() => ({ saveDataUrl: vi.fn() }))
vi.mock('@/lib/saveFile', () => saver)

import { ImportUsersPage } from './ImportUsersPage'

type Answer = { status: number; data?: unknown; headers?: Record<string, string> } | 'lost'
interface Sent { line: number; email: string; display_name: string; role: string }
interface Confirm { import_id: string; password_mode: string; notify: boolean; rows: Sent[] }
type PreviewRow = Sent & { result: string; reason_code: string; reason: string; replaces_deleted: boolean }

const original = api.defaults.adapter

function previewRow(n: number, over: Partial<PreviewRow> = {}): PreviewRow {
  return {
    line: n + 1, email: `p${n}@example.com`, display_name: `Person ${n}`, role: 'user',
    result: 'created', reason_code: '', reason: '', replaces_deleted: false, ...over,
  }
}

const rowsOf = (n: number) => Array.from({ length: n }, (_, i) => previewRow(i + 1))

function previewData(rows: PreviewRow[], over: Record<string, unknown> = {}) {
  const count = (r: string) => rows.filter((x) => x.result === r).length
  return {
    import_id: '11111111-1111-4111-8111-111111111111', header: true, delimiter: ',', rows,
    counts: { created: count('created'), exists: count('exists'), error: count('error'), by_role: { user: 0, staff: 0 } },
    password_modes: { generate: { available: true, why: '' }, none: { available: true, why: '' } },
    email_enabled: true,
    ...over,
  }
}

const createdAll = (body: Confirm): Answer => ({
  status: 200,
  data: {
    rows: body.rows.map((r) => ({ line: r.line, result: 'created', reason_code: '', reason: '', replaces_deleted: false })),
    counts: {},
  },
})

const refusal = (status: number, code: string, message = code, headers?: Record<string, string>): Answer =>
  ({ status, data: { error: { code, message } }, headers })

let previews: InternalAxiosRequestConfig[]
let confirms: Confirm[]

function serve(opts: {
  preview?: () => Answer
  confirm?: (body: Confirm, call: number) => Answer | Promise<Answer>
} = {}) {
  previews = []
  confirms = []
  api.defaults.adapter = async (config) => {
    let answer: Answer = { status: 200, data: {} }
    if (config.url === '/admin/users/import/preview') {
      previews.push(config)
      answer = opts.preview?.() ?? { status: 200, data: previewData(rowsOf(3)) }
    } else if (config.url === '/admin/users/import') {
      const body = JSON.parse(config.data as string) as Confirm
      confirms.push(body)
      answer = await (opts.confirm ?? createdAll)(body, confirms.length)
    }
    if (answer === 'lost') throw new AxiosError('Network Error', 'ERR_NETWORK', config)
    const response = { data: answer.data, status: answer.status, statusText: '', headers: answer.headers ?? {}, config }
    if (answer.status >= 400) throw new AxiosError('failed', String(answer.status), config, null, response as never)
    return response as never
  }
}

beforeEach(() => {
  saver.saveDataUrl.mockReset()
  useAuthStore.setState({
    user: {
      id: 'u-admin', email: 'admin@example.com', display_name: 'An Admin', role: 'admin',
      mfa_enabled: true, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

afterEach(() => {
  api.defaults.adapter = original
  if (reauth.isOpen()) reauth.settle(false)
})

const button = (name: RegExp | string) => screen.getByRole('button', { name })
const radio = (name: RegExp) => screen.getByRole('radio', { name }) as HTMLInputElement
const notifyBox = () => screen.getByRole('checkbox', { name: /email each person/i }) as HTMLInputElement
const csv = () => new File(['email,name\n'], 'people.csv', { type: 'text/csv' })

async function choose() {
  const user = userEvent.setup()
  renderWithQuery(<ImportUsersPage />)
  await user.upload(screen.getByLabelText('CSV file'), csv())
  await waitFor(() => expect((button('Preview') as HTMLButtonElement).disabled).toBe(false))
  return user
}

async function toPreview() {
  const user = await choose()
  await user.click(button('Preview'))
  await screen.findByRole('heading', { name: 'Preview' })
  return user
}

async function start(n: number) {
  const user = await toPreview()
  await user.click(button(`Create ${n} accounts`))
  return user
}

const finished = () => screen.findByRole('heading', { name: 'Import finished' })
const stopped = () => screen.findByRole('heading', { name: 'Import stopped' })

describe('choose', () => {
  it('has no password or text field for a password manager to fill', async () => {
    serve()
    await choose()
    expect(document.querySelectorAll('input:not([type=file]):not([type=radio]):not([type=checkbox])')).toHaveLength(0)
  })

  it('sends the file as CSV with the default role', async () => {
    serve()
    const user = await choose()
    expect(previews[0].params).toEqual({ default_role: 'user' })
    expect(previews[0].headers['Content-Type']).toBe('text/csv')
    await user.selectOptions(screen.getByLabelText('Default role'), 'staff')
    await waitFor(() => expect(previews.at(-1)!.params).toEqual({ default_role: 'staff' }))
  })

  it('disables a mode the server refuses, says why, and picks the other', async () => {
    serve({ preview: () => ({ status: 200, data: previewData(rowsOf(1), {
      password_modes: { generate: { available: false, why: 'Single sign-on is required' }, none: { available: true, why: '' } },
    }) }) })
    await choose()
    expect(radio(/generate a password/i).disabled).toBe(true)
    expect(screen.getByText('Single sign-on is required')).toBeTruthy()
    expect(radio(/no password/i).checked).toBe(true)
  })

  it('defaults to no password when single sign-on is there, and generate when it is not', async () => {
    serve()
    await choose()
    expect(radio(/no password/i).checked).toBe(true)
  })

  it('cannot notify while email is off, and says what that means', async () => {
    serve({ preview: () => ({ status: 200, data: previewData(rowsOf(1), {
      email_enabled: false,
      password_modes: { generate: { available: true, why: '' }, none: { available: false, why: 'No single sign-on is set up' } },
    }) }) })
    await choose()
    expect(radio(/generate a password/i).checked).toBe(true)
    expect(notifyBox().disabled).toBe(true)
    expect(notifyBox().checked).toBe(false)
    const why = document.getElementById(notifyBox().getAttribute('aria-describedby')!)!
    expect(why.textContent).toContain('Sending email is off')
    expect(screen.getByText(/until email is on or an administrator resets the account/)).toBeTruthy()
  })

  it('shows why a file is refused', async () => {
    serve({ preview: () => refusal(400, 'invalid_file', 'the file is not UTF-8 text') })
    const user = userEvent.setup()
    renderWithQuery(<ImportUsersPage />)
    await user.upload(screen.getByLabelText('CSV file'), csv())
    expect((await screen.findByRole('alert')).textContent).toContain('the file is not UTF-8 text')
    expect((button('Preview') as HTMLButtonElement).disabled).toBe(false)
  })
})

describe('preview', () => {
  const mixed = [
    previewRow(1, { replaces_deleted: true }),
    previewRow(2, { result: 'exists', reason: 'an account with this address already exists' }),
    previewRow(3, { result: 'error', role: '', reason_code: 'role_admin', reason: 'administrators are created one at a time' }),
  ]

  it('sums up, filters and focuses its heading', async () => {
    serve({ preview: () => ({ status: 200, data: previewData(mixed) }) })
    const user = await toPreview()
    expect(screen.getByRole('status').textContent).toBe('3 rows: 1 will be created, 1 already exists, 1 error.')
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Preview' }))
    expect(screen.getByText('Replaces a deleted account')).toBeTruthy()
    await user.click(button('Errors (1)'))
    expect(button('Errors (1)').getAttribute('aria-pressed')).toBe('true')
    const table = screen.getByRole('table')
    expect(within(table).queryByText('p1@example.com')).toBeNull()
    expect(within(table).getByText('—')).toBeTruthy()
    expect(button('Create 1 account')).toBeTruthy()
  })

  it('cannot create nothing, and goes back with the file kept', async () => {
    serve({ preview: () => ({ status: 200, data: previewData([mixed[1]]) }) })
    const user = await toPreview()
    expect((button('Create 0 accounts') as HTMLButtonElement).disabled).toBe(true)
    await user.click(button('Back'))
    expect((screen.getByLabelText('CSV file') as HTMLInputElement).files).toHaveLength(1)
  })
})

describe('confirm', () => {
  it('sends only the rows to create, 25 at a time', async () => {
    const rows = [...rowsOf(60), previewRow(61, { result: 'exists' })]
    serve({ preview: () => ({ status: 200, data: previewData(rows) }) })
    await start(60)
    await finished()
    expect(confirms.map((c) => c.rows.length)).toEqual([25, 25, 10])
    expect(confirms[0]).toMatchObject({ import_id: '11111111-1111-4111-8111-111111111111', password_mode: 'none', notify: false })
    expect(confirms[0].rows[0]).toEqual({ line: 2, email: 'p1@example.com', display_name: 'Person 1', role: 'user' })
    expect(screen.getByText('60 created, 1 already existed, 0 errors.')).toBeTruthy()
    expect(screen.getByText('They sign in with single sign-on.')).toBeTruthy()
  })

  it('sends again the rows a partial answer left out', async () => {
    serve({ confirm: (body, n) => createdAll(n === 1 ? { ...body, rows: body.rows.slice(0, 1) } : body) })
    await start(3)
    await finished()
    expect(confirms.map((c) => c.rows.map((r) => r.line))).toEqual([[2, 3, 4], [3, 4]])
  })

  it('waits as long as a 429 says, then sends the chunk again', async () => {
    serve({ confirm: (body, n) => (n === 1 ? refusal(429, 'rate_limited', 'wait', { 'retry-after': '1' }) : createdAll(body)) })
    await start(3)
    expect(await screen.findByText(/trying again in 1 second/i)).toBeTruthy()
    expect(confirms).toHaveLength(1)
    await screen.findByRole('heading', { name: 'Import finished' }, { timeout: 3000 })
    expect(confirms).toHaveLength(2)
  })

  it('can be stopped while waiting, and resumed', async () => {
    serve({ confirm: (body, n) => (n === 1 ? refusal(429, 'rate_limited', 'wait', { 'retry-after': '60' }) : createdAll(body)) })
    const user = await start(3)
    await screen.findByText(/trying again in 60 seconds/i)
    await user.click(button('Stop after this batch'))
    await stopped()
    expect(screen.getByText('0 created, 0 already existed, 0 errors, 3 not run.')).toBeTruthy()
    await user.click(button('Resume'))
    await finished()
    expect(screen.getByText('3 created, 0 already existed, 0 errors.')).toBeTruthy()
  })

  it('stops after the batch in flight', async () => {
    let release!: () => void
    serve({
      preview: () => ({ status: 200, data: previewData(rowsOf(30)) }),
      confirm: async (body) => {
        await new Promise<void>((r) => { release = r })
        return createdAll(body)
      },
    })
    const user = await start(30)
    await user.click(button('Stop after this batch'))
    await act(async () => release())
    await stopped()
    expect(confirms).toHaveLength(1)
    expect(screen.getByText('25 created, 0 already existed, 0 errors, 5 not run.')).toBeTruthy()
  })

  it('sends a chunk again once when the answer is lost', async () => {
    serve({ confirm: (body, n) => (n === 1 ? 'lost' : createdAll(body)) })
    await start(3)
    await finished()
    expect(confirms).toHaveLength(2)
    expect(screen.getByText(/had to be sent again/)).toBeTruthy()
  })

  it('stops, and offers Resume, when it is lost twice', async () => {
    serve({ confirm: () => 'lost' })
    await start(3)
    await stopped()
    expect(confirms).toHaveLength(2)
    expect(screen.getByRole('alert')).toBeTruthy()
    expect(button('Resume')).toBeTruthy()
  })

  it('asks for proof again and carries on with the same chunk', async () => {
    serve({ confirm: (body, n) => (n === 1 ? refusal(403, 'reauth_required') : createdAll(body)) })
    await start(3)
    await waitFor(() => expect(reauth.isOpen()).toBe(true))
    await act(async () => reauth.settle(true))
    await finished()
    expect(confirms[1]).toEqual(confirms[0])
  })

  it('goes back with the box unticked when email has been turned off', async () => {
    let on = true
    serve({
      preview: () => ({ status: 200, data: previewData(rowsOf(3), { email_enabled: on }) }),
      confirm: () => { on = false; return refusal(409, 'email_disabled', 'email is off, so nobody can be notified') },
    })
    const user = await choose()
    await user.click(notifyBox())
    await user.click(button('Preview'))
    await user.click(await screen.findByRole('button', { name: 'Create 3 accounts' }))
    await screen.findByRole('heading', { name: 'Choose a file' })
    await waitFor(() => expect(notifyBox().disabled).toBe(true))
    expect(notifyBox().checked).toBe(false)
    expect(screen.getByRole('alert').textContent).toContain('email is off')
  })

  it('stops without notifying when email goes off part way, and Resume sends without it', async () => {
    serve({
      preview: () => ({ status: 200, data: previewData(rowsOf(30)) }),
      confirm: (body, n) => (n === 2 ? refusal(409, 'email_disabled', 'email is off') : createdAll(body)),
    })
    const user = await choose()
    await user.click(notifyBox())
    await user.click(button('Preview'))
    await user.click(await screen.findByRole('button', { name: 'Create 30 accounts' }))
    await stopped()
    expect(screen.getByRole('alert').textContent).toContain('without emailing')
    await user.click(button('Resume'))
    await finished()
    expect(confirms.map((c) => c.notify)).toEqual([true, true, false])
  })
})

describe('result', () => {
  it('downloads every row of the file as a report', async () => {
    const rows = [
      previewRow(1),
      previewRow(2, { result: 'error', reason: 'bad address' }),
    ]
    serve({ preview: () => ({ status: 200, data: previewData(rows) }) })
    const user = await toPreview()
    await user.click(button('Create 1 account'))
    await finished()
    expect(button('Errors (1)').getAttribute('aria-pressed')).toBe('true')
    expect(screen.getByText('This report contains email addresses.')).toBeTruthy()
    await user.click(button('Download report'))
    const [url, name] = saver.saveDataUrl.mock.calls[0]
    expect(name).toMatch(/^user-import-\d{8}-\d{4}\.csv$/)
    expect(decodeURIComponent(url.split(',').slice(1).join(','))).toBe(
      '\uFEFFline,email,display_name,role,result,reason\r\n'
      + '2,p1@example.com,Person 1,requester,created,\r\n'
      + '3,p2@example.com,Person 2,requester,error,bad address\r\n',
    )
  })
})
