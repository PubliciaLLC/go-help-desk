import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError } from 'axios'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { api } from '@/api/client'
import type { SMTPTestResult, SMTPView } from '@/api/admin'
import { useAuthStore } from '@/store/auth'
import { EmailSendingSettingsPage } from './EmailSendingSettingsPage'

// #872 PR 4: the Sending tab of System -> Email. The page is the server's view
// with the edits on top; every write answers with the new view.

const SETTINGS_VIEW: SMTPView = {
  source: 'settings',
  enabled: true,
  on: true,
  configured: true,
  config: { host: 'smtp.example.com', port: 587, user: 'help', from: 'help@example.com', security: 'auto' },
  password_set: true,
  password_unreadable: false,
  environment: { claims: false, missing: [], ignored: [] },
  stored: { host: 'smtp.example.com', password_set: true },
  stored_overridden: false,
}

const NONE_VIEW: SMTPView = {
  ...SETTINGS_VIEW,
  source: 'none',
  on: false,
  configured: false,
  config: { host: '', port: 587, user: '', from: '', security: 'auto' },
  password_set: false,
  stored: { host: null, password_set: false },
}

const ENV_VIEW: SMTPView = {
  ...SETTINGS_VIEW,
  source: 'environment',
  stored: { host: null, password_set: false },
  environment: { claims: true, missing: [], ignored: [] },
  config: { host: 'mail.internal', port: 25, user: '', from: 'help@example.com', security: 'auto' },
  password_set: false,
}

const ADMIN = {
  id: 'u-1',
  email: 'admin@example.com',
  display_name: 'Ada Admin',
  role: 'admin' as const,
  mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

const ACCEPTED: SMTPTestResult = { ok: true, stage: 'done', tls: 'starttls', authenticated: true, code: 250, message: 'OK' }

let current: SMTPView

beforeEach(() => {
  current = SETTINGS_VIEW
  useAuthStore.setState({ user: ADMIN })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/email/smtp') return Promise.resolve({ data: current })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
  }) as never)
  vi.spyOn(api, 'put').mockImplementation((() => Promise.resolve({ data: current })) as never)
  vi.spyOn(api, 'delete').mockImplementation((() => Promise.resolve({ data: current })) as never)
  vi.spyOn(api, 'post').mockImplementation((() => Promise.resolve({ data: ACCEPTED })) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } },
  })
  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/admin/settings/email/sending', component: EmailSendingSettingsPage }),
      createRoute({ getParentRoute: () => root, path: '/dashboard', component: () => <div>Dashboard stub</div> }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/admin/settings/email/sending'] }),
  })
  const { unmount } = render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return { router, queryClient, unmount }
}

function refusal(status: number, code: string, message: string) {
  return new AxiosError(message, String(status), undefined, undefined, {
    status,
    data: { error: { code, message } },
  } as never)
}

const switchEl = () => (screen.findByRole('switch') as unknown as Promise<HTMLElement>)
const saveButton = () => screen.queryByRole('button', { name: 'Save' })
const textbox = (name: string) => screen.queryByRole('textbox', { name })
const field = (label: string) => screen.findByLabelText(label) as Promise<HTMLInputElement>
const sendTo = () => screen.findByRole('textbox', { name: 'Send to' })

async function loaded() {
  await screen.findByRole('heading', { level: 1, name: 'Email' })
  await screen.findByRole('heading', { level: 2, name: 'Sending' })
}

async function typeInto(label: string, text: string) {
  const box = await field(label)
  await userEvent.type(box, text)
  return box
}

function lastPut(url: string) {
  const calls = vi.mocked(api.put).mock.calls.filter(([u]) => u === url)
  return calls[calls.length - 1]?.[1] as Record<string, unknown>
}

async function expectSwitch(checked: boolean) {
  const sw = (await switchEl()) as HTMLButtonElement
  expect(sw.getAttribute('aria-checked')).toBe(String(checked))
  expect(sw.disabled).toBe(false)
}
const hasButton = (name: string) => screen.queryByRole('button', { name }) !== null
const mainTextboxes = () => screen.getByRole('main').querySelectorAll('input[type="text"], input[type="email"], input[type="password"], select, textarea')

describe('the Sending screen states', () => {
  it('state 1: not set up and switched on: the form is open, nothing is sent yet', async () => {
    current = NONE_VIEW
    renderPage()
    await loaded()
    expect(await screen.findByText(/Email is not set up, so nothing is sent/)).toBeTruthy()
    await expectSwitch(true)
    expect(textbox('Host')).toBeTruthy()
    expect(saveButton()).toBeTruthy()
    expect(hasButton('Remove these settings')).toBe(false)
    expect(hasButton('Clear saved settings')).toBe(false)
    expect(hasButton('Send test')).toBe(true)
  })

  it('state 2: not set up and switched off: the form is open, sending stays off', async () => {
    current = { ...NONE_VIEW, enabled: false }
    renderPage()
    await loaded()
    expect(await screen.findByText(/Email is not set up, and sending is off/)).toBeTruthy()
    await expectSwitch(false)
    expect(textbox('Host')).toBeTruthy()
    expect(saveButton()).toBeTruthy()
    expect(hasButton('Remove these settings')).toBe(false)
    expect(hasButton('Send test')).toBe(true)
  })

  it('state 3: set up from settings and switched on: the form and Remove these settings', async () => {
    renderPage()
    await loaded()
    expect(await screen.findByText('Email is sent through smtp.example.com.')).toBeTruthy()
    await expectSwitch(true)
    expect(textbox('Host')).toBeTruthy()
    expect(saveButton()).toBeTruthy()
    expect(hasButton('Remove these settings')).toBe(true)
    expect(hasButton('Clear saved settings')).toBe(false)
    expect(hasButton('Send test')).toBe(true)
  })

  it('state 4: set up from settings and switched off: the form stays, sending is off', async () => {
    current = { ...SETTINGS_VIEW, enabled: false }
    renderPage()
    await loaded()
    expect(await screen.findByText(/Sending is off. Sign-up, guest links/)).toBeTruthy()
    await expectSwitch(false)
    expect(textbox('Host')).toBeTruthy()
    expect(hasButton('Remove these settings')).toBe(true)
    expect(hasButton('Send test')).toBe(true)
  })

  it('state 5: set up by the environment and switched on: read only, no Save', async () => {
    current = ENV_VIEW
    renderPage()
    await loaded()
    expect(await screen.findByText('Email is sent through mail.internal.')).toBeTruthy()
    await expectSwitch(true)
    expect(textbox('Host')).toBeNull()
    expect(saveButton()).toBeNull()
    expect(hasButton('Remove these settings')).toBe(false)
    expect(hasButton('Clear saved settings')).toBe(false)
    expect(hasButton('Send test')).toBe(true)
    expect(mainTextboxes()).toHaveLength(1)
  })

  it('state 6: set up by the environment and switched off: read only, the switch still works', async () => {
    current = { ...ENV_VIEW, enabled: false }
    renderPage()
    await loaded()
    expect(await screen.findByText(/Sending is off/)).toBeTruthy()
    await expectSwitch(false)
    expect(textbox('Host')).toBeNull()
    expect(saveButton()).toBeNull()
    expect(hasButton('Clear saved settings')).toBe(false)
    expect(mainTextboxes()).toHaveLength(1)
  })

  it('state 7: the environment overrides saved settings: the saved box and Clear saved settings', async () => {
    current = {
      ...ENV_VIEW,
      stored_overridden: true,
      stored: { host: 'old.example.com', password_set: true },
    }
    renderPage()
    await loaded()
    expect(await screen.findByText(/Saved settings, not in use/)).toBeTruthy()
    await expectSwitch(true)
    expect(hasButton('Clear saved settings')).toBe(true)
    expect(saveButton()).toBeNull()
    expect(hasButton('Remove these settings')).toBe(false)
    expect(mainTextboxes()).toHaveLength(1)
  })

  it('state 8: the environment overrides saved settings and sending is switched off: the off text, the saved box, Clear saved settings', async () => {
    current = {
      ...ENV_VIEW,
      enabled: false,
      stored_overridden: true,
      stored: { host: 'old.example.com', password_set: false },
    }
    renderPage()
    await loaded()
    expect(await screen.findByText(/Sending is off. Sign-up, guest links/)).toBeTruthy()
    expect(await screen.findByText(/Saved settings, not in use/)).toBeTruthy()
    await expectSwitch(false)
    expect(hasButton('Clear saved settings')).toBe(true)
    expect(saveButton()).toBeNull()
    expect(hasButton('Send test')).toBe(true)
    expect(mainTextboxes()).toHaveLength(1)
  })
})

describe('the environment and the form', () => {
  it('a half-set environment names the missing variable and shows no form', async () => {
    current = { ...ENV_VIEW, environment: { claims: true, missing: ['SMTP_HOST', 'SMTP_FROM'], ignored: [] } }
    renderPage()
    await loaded()
    expect(await screen.findByText(/SMTP_HOST and SMTP_FROM/)).toBeTruthy()
    expect(textbox('Host')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
  })

  it('variables the environment sets but does not use are named', async () => {
    current = { ...NONE_VIEW, environment: { claims: false, missing: [], ignored: ['SMTP_USER', 'SMTP_PASSWORD'] } }
    renderPage()
    await loaded()
    expect(await screen.findByText(/SMTP_USER and SMTP_PASSWORD are set in the environment but not used/)).toBeTruthy()
  })

  it('an unreadable password asks for it again', async () => {
    current = { ...SETTINGS_VIEW, password_unreadable: true, password_set: false }
    renderPage()
    await loaded()
    expect(await screen.findByText('Email is failing: the saved password cannot be read. Enter it again below.')).toBeTruthy()
    expect(await screen.findByText('The saved password cannot be read. Enter it again.')).toBeTruthy()
  })

  it('opening and leaving untouched never prompts; an edit prompts; an edit typed back does not', async () => {
    const untouched = renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('link', { name: 'Dashboard' }))
    await waitFor(() => expect(untouched.router.state.location.pathname).toBe('/dashboard'))
    expect(screen.queryByText('Leave without saving?')).toBeNull()
    untouched.unmount()

    const edited = renderPage()
    await loaded()
    await typeInto('Host', 'x')
    await userEvent.click(await screen.findByRole('link', { name: 'Dashboard' }))
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Stay' }))
    expect(edited.router.state.location.pathname).toBe('/admin/settings/email/sending')
    edited.unmount()

    renderPage()
    await loaded()
    const host = await typeInto('Host', 'y')
    await userEvent.type(host, '{Backspace}')
    await userEvent.click(await screen.findByRole('link', { name: 'Dashboard' }))
    await waitFor(() => expect(screen.getByText('Dashboard stub')).toBeTruthy())
    expect(screen.queryByText('Leave without saving?')).toBeNull()
  })

  it('the fields ask password managers to stay out', async () => {
    renderPage()
    await loaded()
    for (const label of ['Host', 'Port', 'User name', 'Password', 'From address']) {
      const box = await field(label)
      expect(box.getAttribute('data-1p-ignore')).not.toBeNull()
      expect(box.getAttribute('data-lpignore')).toBe('true')
      expect(box.getAttribute('data-bwignore')).toBe('true')
      expect(box.getAttribute('data-form-type')).toBe('other')
      expect(box.getAttribute('autocomplete')).toBe(label === 'Password' ? 'new-password' : 'off')
    }
  })

  it('save sends no password key when the box was not touched, or was emptied again', async () => {
    renderPage()
    await loaded()
    await typeInto('Host', 'z')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.put).toHaveBeenCalled())
    expect('password' in (lastPut('/admin/email/smtp') as object)).toBe(false)

    await typeInto('From address', 'w')
    const pw = await field('Password')
    await userEvent.type(pw, 'q')
    await userEvent.type(pw, '{Backspace}')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(vi.mocked(api.put).mock.calls.length).toBeGreaterThan(1))
    expect('password' in (lastPut('/admin/email/smtp') as object)).toBe(false)
  })

  it('a typed password is sent, and the box is empty after the save', async () => {
    renderPage()
    await loaded()
    await typeInto('Password', 'hunter2')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(lastPut('/admin/email/smtp')?.password).toBe('hunter2'))
    expect((await field('Password')).value).toBe('')
  })

  it('Remove password sends an empty string on save; Keep password takes it back', async () => {
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove password' }))
    expect(await screen.findByText('The saved password is removed when you save.')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(lastPut('/admin/email/smtp')?.password).toBe(''))

    // Same page again, from the top.
    cleanup()
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove password' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Keep password' }))
    expect(saveButton()).toBeTruthy()
    expect((saveButton() as HTMLButtonElement).disabled).toBe(true)
  })

  it('a port that is not a number is sent as 0', async () => {
    renderPage()
    await loaded()
    await typeInto('Port', 'abc')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(lastPut('/admin/email/smtp')?.port).toBe(0))
  })

  it.each([
    ['invalid_smtp_host', 'Host', 'smtp-host'],
    ['smtp_address_refused', 'Host', 'smtp-host'],
    ['smtp_none_needs_private', 'Host', 'smtp-host'],
    ['invalid_smtp_port', 'Port', 'smtp-port'],
    ['invalid_smtp_from', 'From address', 'smtp-from'],
    ['invalid_smtp_user', 'User name', 'smtp-user'],
    ['invalid_smtp_password', 'Password', 'smtp-password'],
    ['smtp_password_required', 'Password', 'smtp-password'],
    ['invalid_smtp_security', 'Encryption', 'smtp-security'],
    ['smtp_credentials_need_tls', 'Encryption', 'smtp-security'],
  ])('each field refusal shows under its field and takes focus: %s', async (code, label, id) => {
    vi.spyOn(api, 'put').mockRejectedValueOnce(refusal(400, code, `The ${label} is wrong.`))
    renderPage()
    await loaded()
    await typeInto('Host', 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(`The ${label} is wrong.`)).toBeTruthy()
    await waitFor(() => expect(document.activeElement?.id).toBe(id))
    const box = document.getElementById(id) as HTMLElement
    expect(box.getAttribute('aria-invalid')).toBe('true')
    expect(box.getAttribute('aria-describedby')).toContain(`${id}-error`)
  })

  it('a 409 on save turns the page read-only', async () => {
    vi.spyOn(api, 'put').mockImplementationOnce((() => {
      current = ENV_VIEW
      return Promise.reject(refusal(409, 'smtp_managed_by_environment', 'Managed by the environment.'))
    }) as never)
    renderPage()
    await loaded()
    await typeInto('Host', 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/Managed by the server's environment/)).toBeTruthy()
    expect(textbox('Host')).toBeNull()
    expect(saveButton()).toBeNull()
  })

  it('a failed save keeps what was typed', async () => {
    vi.spyOn(api, 'put').mockRejectedValueOnce(refusal(500, 'internal', 'Something broke.'))
    renderPage()
    await loaded()
    const host = await typeInto('Host', 'typed.example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Something broke.')).toBeTruthy()
    expect(host.value).toBe('smtp.example.comtyped.example.com')
  })

  it('something typed during a save is kept', async () => {
    let answer: (v: { data: SMTPView }) => void = () => {}
    vi.spyOn(api, 'put').mockImplementationOnce((() => new Promise<{ data: SMTPView }>((r) => { answer = r })) as never)
    renderPage()
    await loaded()
    await typeInto('Host', 'a')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const from = await typeInto('From address', 'b')
    await act(async () => answer({ data: SETTINGS_VIEW }))
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
    expect(from.value).toBe('help@example.comb')
  })
})

describe('the sending switch', () => {
  it('the switch sends the new value and moves only on the answer', async () => {
    let answer: (v: { data: SMTPView }) => void = () => {}
    vi.spyOn(api, 'put').mockImplementationOnce((() => new Promise<{ data: SMTPView }>((r) => { answer = r })) as never)
    renderPage()
    await loaded()
    await userEvent.click(await switchEl())
    expect(api.put).toHaveBeenCalledWith('/admin/email/sending', { enabled: false })
    expect((await switchEl()).getAttribute('aria-checked')).toBe('true')
    await act(async () => answer({ data: { ...SETTINGS_VIEW, enabled: false, on: false } }))
    await waitFor(() => expect((screen.getByRole('switch')).getAttribute('aria-checked')).toBe('false'))
  })

  it('a refused switch stays and says why', async () => {
    vi.spyOn(api, 'put').mockRejectedValueOnce(refusal(409, 'email_not_configured', 'No mail server is set up.'))
    renderPage()
    await loaded()
    await userEvent.click(await switchEl())
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(screen.getByText('No mail server is set up.')).toBeTruthy()
    expect((screen.getByRole('switch')).getAttribute('aria-checked')).toBe('true')
  })

  it('a write refreshes the server notices and the site settings', async () => {
    const { queryClient } = renderPage()
    await loaded()
    const spy = vi.spyOn(queryClient, 'invalidateQueries')
    await userEvent.click(await switchEl())
    await waitFor(() => expect(spy).toHaveBeenCalledWith({ queryKey: ['security-warnings'] }))
    expect(spy).toHaveBeenCalledWith({ queryKey: ['site-config'] })
  })
})

describe('removing the settings', () => {
  it('Remove these settings asks, deletes, and focuses the status line', async () => {
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove these settings' }))
    expect(await screen.findByText('Remove these settings?')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Remove settings' }))
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith('/admin/email/smtp'))
    await waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('status'))
  })

  it("Clear saved settings keeps the environment's server", async () => {
    current = { ...ENV_VIEW, stored_overridden: true, stored: { host: 'old.example.com', password_set: false } }
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Clear saved settings' }))
    expect(await screen.findByText('Clear the saved settings?')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Clear settings' }))
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith('/admin/email/smtp'))
    expect(await screen.findByText('Email is sent through mail.internal.')).toBeTruthy()
  })
})

describe('the test send', () => {
  it('the test goes to my own address, without a draft when nothing was edited, and with the form when it was', async () => {
    renderPage()
    await loaded()
    expect((await sendTo() as HTMLInputElement).value).toBe('admin@example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1))
    expect(vi.mocked(api.post).mock.calls[0][1]).toEqual({ to: 'admin@example.com', draft: undefined })

    await typeInto('Host', 'edited.example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2))
    const body = vi.mocked(api.post).mock.calls[1][1] as { draft: { host: string } }
    expect(body.draft.host).toBe('smtp.example.comedited.example.com')
  })

  it.each([
    ['connect', 'Could not connect to smtp.example.com. Check the host and port.'],
    ['tls', 'The connection could not be encrypted. Check the port and the encryption.'],
    ['auth', 'Signing in failed. Check the user name and password.'],
    ['mail_from', 'The from address was not accepted.'],
    ['rcpt', 'The address the test goes to was not accepted.'],
    ['data', 'The message was not accepted.'],
  ] as const)('each failed stage reads in plain words: %s', async (stage, sentence) => {
    vi.spyOn(api, 'post').mockResolvedValueOnce({
      data: { ok: false, stage, tls: 'none', authenticated: false, code: null, message: 'detail text' },
    } as never)
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText(sentence)).toBeTruthy()
    expect(screen.getByText('Details: detail text')).toBeTruthy()
  })

  it('an accepted test says how the connection was made', async () => {
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('smtp.example.com accepted the message for admin@example.com. Check that it arrives.')).toBeTruthy()
    expect(screen.getByText('The connection was encrypted (STARTTLS) and signed in.')).toBeTruthy()
  })

  it('the sixth test says to wait', async () => {
    vi.spyOn(api, 'post').mockRejectedValueOnce(refusal(429, 'rate_limited', 'Too many test attempts.'))
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('Too many tests. Wait up to 10 minutes, then try again.')).toBeTruthy()
  })

  it('a failed read shows the error and no form', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(refusal(500, 'internal', 'The server is down.'))
    renderPage()
    await screen.findByRole('heading', { level: 1, name: 'Email' })
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(textbox('Host')).toBeNull()
  })
})

// What the mutation pass found was unguarded: each of these is one behaviour
// the screen must keep.
describe('what the screen must keep', () => {
  it('the password box is a password field', async () => {
    renderPage()
    await loaded()
    expect(((await field('Password')) as HTMLInputElement).type).toBe('password')
  })

  it('Remove password works while the saved password cannot be read', async () => {
    current = { ...SETTINGS_VIEW, password_unreadable: true, password_set: false }
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove password' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(lastPut('/admin/email/smtp')?.password).toBe(''))
  })

  it('the test sends the password that was typed, not the saved one', async () => {
    renderPage()
    await loaded()
    await typeInto('Password', 'hunter2')
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1))
    const body = vi.mocked(api.post).mock.calls[0][1] as { draft: { password?: string } }
    expect(body.draft.password).toBe('hunter2')
  })

  it('the environment never sends a draft with the test', async () => {
    current = ENV_VIEW
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Send test' }))
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1))
    expect((vi.mocked(api.post).mock.calls[0][1] as { draft?: unknown }).draft).toBeUndefined()
  })

  it('removing the settings clears the edits: the form shows what the server now holds', async () => {
    renderPage()
    await loaded()
    await typeInto('Host', 'x')
    current = NONE_VIEW
    await userEvent.click(await screen.findByRole('button', { name: 'Remove these settings' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Remove settings' }))
    await waitFor(() => expect(api.delete).toHaveBeenCalled())
    await waitFor(() => expect((textbox('Host') as HTMLInputElement).value).toBe(''))
  })

  it('a removal that fails says so in the dialog', async () => {
    vi.spyOn(api, 'delete').mockRejectedValueOnce(refusal(500, 'internal', 'The server would not remove them.'))
    renderPage()
    await loaded()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove these settings' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Remove settings' }))
    expect(await screen.findByText('The server would not remove them.')).toBeTruthy()
  })

  it('a removal clears an old test refusal', async () => {
    vi.spyOn(api, 'post').mockRejectedValueOnce(refusal(500, 'internal', 'Test refused.'))
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('Test refused.')).toBeTruthy()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove these settings' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Remove settings' }))
    await waitFor(() => expect(screen.queryByText('Test refused.')).toBeNull())
  })

  it('one refusal at a time: a test starts by clearing the save refusal', async () => {
    vi.spyOn(api, 'put').mockRejectedValueOnce(refusal(500, 'internal', 'Save refused.'))
    vi.spyOn(api, 'post').mockRejectedValueOnce(refusal(500, 'internal', 'Test refused.'))
    renderPage()
    await loaded()
    await typeInto('Host', 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Save refused.')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('Test refused.')).toBeTruthy()
    expect(screen.queryByText('Save refused.')).toBeNull()
  })

  it('a save shows Saved. and the form is clean again', async () => {
    renderPage()
    await loaded()
    await typeInto('From address', 'z')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Saved.')).toBeTruthy()
    expect((screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('a field typed during a save keeps its edit, and the password box is empty after it', async () => {
    let answer: (v: { data: SMTPView }) => void = () => {}
    vi.spyOn(api, 'put').mockImplementationOnce((() => new Promise<{ data: SMTPView }>((r) => { answer = r })) as never)
    renderPage()
    await loaded()
    await typeInto('Password', 'p1')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const from = await typeInto('From address', 'q')
    await act(async () => answer({ data: SETTINGS_VIEW }))
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
    await waitFor(async () => expect(((await field('Password')).value)).toBe(''))
    expect(from.value).toBe('help@example.comq')
  })

  it('a double click on the switch sends one write', async () => {
    let answer: (v: { data: SMTPView }) => void = () => {}
    vi.spyOn(api, 'put').mockImplementationOnce((() => new Promise<{ data: SMTPView }>((r) => { answer = r })) as never)
    renderPage()
    await loaded()
    await userEvent.dblClick(await switchEl())
    expect(vi.mocked(api.put).mock.calls.filter(([u]) => u === '/admin/email/sending')).toHaveLength(1)
    await act(async () => answer({ data: { ...SETTINGS_VIEW, enabled: false, on: false } }))
  })

  it('the result names the host that was tested, even after the form changes', async () => {
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('smtp.example.com accepted the message for admin@example.com. Check that it arrives.')).toBeTruthy()
    await typeInto('Host', 'z')
    expect(screen.getByText('smtp.example.com accepted the message for admin@example.com. Check that it arrives.')).toBeTruthy()
  })

  it('the Send to box asks password managers to stay out', async () => {
    renderPage()
    await loaded()
    const to = (await sendTo()) as HTMLInputElement
    expect(to.getAttribute('data-1p-ignore')).not.toBeNull()
    expect(to.getAttribute('data-lpignore')).toBe('true')
    expect(to.getAttribute('data-bwignore')).toBe('true')
    expect(to.getAttribute('data-form-type')).toBe('other')
  })

  it.each([
    [true, 'Set in the environment'],
    [false, 'None'],
  ])('the environment Password row says the password is set or not: %s', async (passwordSet, words) => {
    current = { ...ENV_VIEW, password_set: passwordSet }
    renderPage()
    await loaded()
    const row = (await screen.findByText('Password', { selector: 'dt' })).nextElementSibling
    expect(row?.textContent).toBe(words)
  })

  it('a cancelled confirmation is not shown as an error', async () => {
    vi.spyOn(api, 'put').mockRejectedValueOnce(refusal(403, 'reauth_required', "Confirm it's you to continue."))
    renderPage()
    await loaded()
    await typeInto('Host', 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.put).toHaveBeenCalled())
    expect(screen.queryByText("Confirm it's you to continue.")).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('a test with no server says to save one first, not the server text', async () => {
    current = NONE_VIEW
    vi.spyOn(api, 'post').mockRejectedValueOnce(refusal(409, 'email_not_configured', 'email is not set up: there is no server to test'))
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('Save a mail server above first, then send the test.')).toBeTruthy()
    expect(screen.queryByText(/email is not set up/)).toBeNull()
  })

  it('a refused address says nothing about encryption or sign-in', async () => {
    vi.spyOn(api, 'post').mockResolvedValueOnce({
      data: { ok: false, stage: 'mail_from', tls: 'none', authenticated: false, code: null, message: 'The sender or recipient address is not valid for this server.' },
    } as never)
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('The from address was not accepted.')).toBeTruthy()
    expect(screen.queryByText(/The connection was|signed in/)).toBeNull()
  })

  it('without a user name an accepted test does not mention sign-in', async () => {
    current = { ...SETTINGS_VIEW, config: { ...SETTINGS_VIEW.config, user: '' } }
    renderPage()
    await loaded()
    await userEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('The connection was encrypted (STARTTLS).')).toBeTruthy()
  })

  it('the sent line is green only when mail is on', async () => {
    current = { ...SETTINGS_VIEW, on: false }
    renderPage()
    await loaded()
    const line = await screen.findByText('Email is sent through smtp.example.com.')
    expect(line.className).not.toContain('text-success-fg')
  })
})
