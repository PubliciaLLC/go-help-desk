import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, fireEvent } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'

// #170 and the 1.3.0 post-upgrade wizard: one heading per step, each step shows
// today's setting, says what changed, and saves through the ordinary settings
// API. Skip leaves the setting alone. Finishing or skipping the last step
// records the wizard as seen.

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))

import { AfterUpgradePage } from './AfterUpgradePage'

const UPDATE_LABEL = 'Check for new releases (contacts GitHub once a week; sends nothing about your server)'

function serve(settings: Record<string, unknown> = {}, opts: { email?: boolean; old?: number } = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: settings })
    if (url === '/admin/security-warnings') {
      return Promise.resolve({ data: { insecure_secrets: [], email: { enabled: opts.email ?? true } } })
    }
    if (url === '/admin/post-upgrade') return Promise.resolve({ data: { old_password_accounts: opts.old ?? 0, factor_holders: { admin: 0, staff: 0, user: 0 } } })
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  return vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as any)
}

// What an upgrade from 1.2 leaves behind: migration 000052 turned the three
// staff-email overrides off, and 000067 the fourth, SLA alerts (#670).
const UPGRADED = {
  staff_email_assigned_override: 'off',
  staff_email_activity_override: 'off',
  staff_email_group_override: 'off',
  staff_email_sla_override: 'off',
}

const heading = () => screen.getByRole('heading', { level: 2 }).textContent
const button = (name: string) => screen.getByRole('button', { name })
const patches = (patch: ReturnType<typeof serve>) => patch.mock.calls.map((c) => c[1])

async function opened() {
  renderWithQuery(<AfterUpgradePage />)
  await screen.findByRole('heading', { level: 2 })
}

beforeEach(() => navigate.mockClear())
afterEach(() => vi.restoreAllMocks())

describe('the post-upgrade wizard', () => {
  it('has one h1, then one h2 per step, in the agreed order', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)

    const seen: (string | null)[] = []
    for (let i = 0; i < 6; i++) {
      seen.push(heading())
      await user.click(button(i === 5 ? 'Finish' : 'Next'))
      if (i < 5) await waitFor(() => expect(heading()).not.toBe(seen[i]))
    }
    expect(seen).toEqual([
      'Weekly check for new releases',
      'Staff email notifications',
      'Staff API keys',
      'AI assistant connections',
      'Reset window for old passwords',
      'Copy recipients',
    ])
  })

  it('step 1 shows today’s setting, unchecked, and saves a ticked box', async () => {
    const patch = serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    const box = screen.getByLabelText(UPDATE_LABEL) as HTMLInputElement
    expect(box.type).toBe('checkbox')
    expect(box.checked).toBe(false)
    expect(screen.getByText(/currently: off/i)).toBeTruthy()

    await user.click(box)
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { update_check_enabled: true })
    expect(await screen.findByRole('heading', { level: 2, name: 'Staff email notifications' })).toBeTruthy()
  })

  it('Skip leaves a step alone even after it was edited', async () => {
    const patch = serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await user.click(screen.getByLabelText(UPDATE_LABEL))
    await user.click(button('Skip'))
    await screen.findByRole('heading', { level: 2, name: 'Staff email notifications' })
    expect(patch).not.toHaveBeenCalled()

    // And a later save does not carry the skipped step's edit along.
    await user.selectOptions(screen.getByLabelText(/staff email/i), 'on')
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patches(patch)[0]).not.toHaveProperty('update_check_enabled')
  })

  it('step 2 says what 1.3.0 did, shows today’s value and saves all four overrides', async () => {
    const patch = serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await user.click(button('Skip'))
    expect(screen.getByText(/turned them off/i)).toBeTruthy()
    expect(screen.getByText(/currently: off for everyone/i)).toBeTruthy()

    await user.selectOptions(screen.getByLabelText(/staff email/i), 'user')
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', {
      staff_email_assigned_override: 'user',
      staff_email_activity_override: 'user',
      staff_email_group_override: 'user',
      staff_email_sla_override: 'user',
    })
  })

  it('step 2 explains the fourth switch, SLA alerts, and that it follows the same choice', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await user.click(button('Skip'))
    await screen.findByRole('heading', { level: 2, name: 'Staff email notifications' })
    const text = (document.body.textContent ?? '').replace(/\s+/g, ' ')
    expect(text).toMatch(/fourth(, | )SLA alerts/i)
    expect(text).toMatch(/breached or is at risk/i)
    expect(text).toContain('the SLA alerts setting under System → Email decides whether those alerts are sent at all')
    expect(text).not.toContain('under Features')
  })

  it('step 3 saves the staff-keys switch and the lifetime', async () => {
    const patch = serve({ ...UPGRADED, staff_can_create_api_keys: false })
    const user = userEvent.setup()
    await opened()
    await user.click(button('Skip'))
    await user.click(button('Skip'))
    expect(heading()).toBe('Staff API keys')

    await user.click(screen.getByLabelText(/staff may create their own api keys/i))
    // The slider has six stops: 1..5 years and Never. Move it to 3 years.
    fireEvent.change(screen.getByRole('slider'), { target: { value: '3' } })
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', {
      staff_can_create_api_keys: true,
      api_key_max_lifetime_years: 3,
    })
  })

  it('step 5 shows the count and email status, and saves the window', async () => {
    const patch = serve({ ...UPGRADED, password_rehash_grace_days: 30 }, { old: 7, email: false })
    const user = userEvent.setup()
    await opened()
    for (let i = 0; i < 4; i++) await user.click(button('Skip'))
    expect(heading()).toBe('Reset window for old passwords')
    await waitFor(() => expect(screen.getByText(/7 accounts/i)).toBeTruthy())
    expect(screen.getByText(/email is not set up/i)).toBeTruthy()

    const days = screen.getByLabelText(/days before an old password must be reset/i)
    await user.clear(days)
    await user.type(days, '60')
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { password_rehash_grace_days: 60 })

    // The copy-recipients step follows; the last step's seen flag goes with its write.
    await waitFor(() => expect(heading()).toBe('Copy recipients'))
    await user.click(button('Finish'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(2))
    expect(patch).toHaveBeenLastCalledWith('/admin/settings', { post_upgrade_130_seen: true })
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
  })

  it('step 5 says reset links can be mailed when email is set up', async () => {
    serve(UPGRADED, { old: 1, email: true })
    const user = userEvent.setup()
    await opened()
    for (let i = 0; i < 4; i++) await user.click(button('Skip'))
    await waitFor(() => expect(screen.getByText(/1 account\b/i)).toBeTruthy())
    expect(screen.getByText(/reset links can be emailed/i)).toBeTruthy()
  })

  it('skipping every step changes nothing but records the wizard as seen', async () => {
    const patch = serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    for (let i = 0; i < 6; i++) await user.click(button('Skip'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { post_upgrade_130_seen: true })
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
  })

  it('Back returns to the previous step', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    expect((button('Back') as HTMLButtonElement).disabled).toBe(true)
    await user.click(button('Skip'))
    await user.click(button('Back'))
    expect(heading()).toBe('Weekly check for new releases')
  })

  it('moves focus to the new step’s heading so a screen reader announces it', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await user.click(button('Skip'))
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 2 }))
    expect(screen.getByText(/step 2 of 6/i)).toBeTruthy()
  })

  it('keeps the administrator on the step and says why when the server refuses', async () => {
    const patch = serve(UPGRADED)
    patch.mockRejectedValueOnce({ isAxiosError: true, response: { data: { error: { message: 'nope' } } } })
    const user = userEvent.setup()
    await opened()
    await user.click(screen.getByLabelText(UPDATE_LABEL))
    await user.click(button('Next'))
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(heading()).toBe('Weekly check for new releases')
  })
})

// The last step (#536): guest file uploads. It only makes sense while guest
// submission is on, so it is part of the wizard only then.
describe('the guest file uploads step', () => {
  const GUESTS_ON = { ...UPGRADED, guest_submission_enabled: true }

  async function toStep5(user: ReturnType<typeof userEvent.setup>) {
    for (let i = 0; i < 6; i++) await user.click(button('Skip'))
    expect(heading()).toBe('Guest file uploads')
  }

  it('comes last, says what changed, and shows today\u2019s setting (off)', async () => {
    serve(GUESTS_ON)
    const user = userEvent.setup()
    await opened()
    expect(screen.getByText(/step 1 of 7/i)).toBeTruthy()
    await toStep5(user)
    expect(screen.getByText(/in 1\.2, a guest could upload files through the api/i)).toBeTruthy()
    expect(screen.getByText(/1\.3\.0 switches that off/i)).toBeTruthy()
    expect(screen.getByText(/currently: guest uploads are off/i)).toBeTruthy()
    expect(button('Finish')).toBeTruthy()
  })

  it('saves the switch, size, per-ticket and per-hour limits through the settings API', async () => {
    const patch = serve(GUESTS_ON)
    const user = userEvent.setup()
    await opened()
    await toStep5(user)

    // The limits are unavailable until uploads are switched on.
    expect((screen.getByRole('slider') as HTMLInputElement).disabled).toBe(true)
    await user.click(screen.getByLabelText('Guests may attach files'))
    fireEvent.change(screen.getByRole('slider'), { target: { value: '10' } })
    const perTicket = screen.getByLabelText('Most files a guest can attach to one ticket')
    await user.clear(perTicket)
    await user.type(perTicket, '8')
    const perHour = screen.getByLabelText('Guest uploads per ticket per hour')
    await user.clear(perHour)
    await user.type(perHour, '6')
    await user.click(button('Finish'))

    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', {
      guest_attachments_enabled: true,
      guest_attachment_max_mb: 10,
      guest_attachment_max_per_ticket: 8,
      guest_attachment_uploads_per_hour: 6,
      post_upgrade_130_seen: true,
    })
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
  })

  // #673: the slider tops out at the stored per-file limit, 25 when none is stored.
  it.each([
    ['none stored', GUESTS_ON, '25'],
    ['40 stored', { ...GUESTS_ON, attachment_max_mb: 40 }, '40'],
    ['out of range stored', { ...GUESTS_ON, attachment_max_mb: 500 }, '25'],
  ])('the size slider tops out at the per-file limit (%s)', async (_n, settings, top) => {
    serve(settings)
    const user = userEvent.setup()
    await opened()
    await toStep5(user)
    const slider = screen.getByRole('slider') as HTMLInputElement
    expect(slider.max).toBe(top)
    expect(Array.from(screen.getByTestId('guest-size-ticks').children).map((c) => c.textContent)).toEqual(['1 MB', `${top} MB`])
    expect(screen.getByText(
      `The largest file a guest may attach. It can never exceed the per-file limit for every upload, ${top} MB, set under System → File Attachments.`,
    )).toBeTruthy()
  })

  it('Skip leaves uploads off: nothing but the seen flag is sent', async () => {
    const patch = serve(GUESTS_ON)
    const user = userEvent.setup()
    await opened()
    await toStep5(user)
    await user.click(screen.getByLabelText('Guests may attach files'))
    await user.click(button('Skip'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { post_upgrade_130_seen: true })
  })

  it.each([
    ['off', { ...UPGRADED, guest_submission_enabled: false }],
    ['never set', UPGRADED],
  ])('is not a step while guest submission is %s, and the wizard says why', async (_n, settings) => {
    serve(settings)
    const user = userEvent.setup()
    await opened()
    expect(screen.getByText(/step 1 of 6/i)).toBeTruthy()
    for (let i = 0; i < 5; i++) await user.click(button('Skip'))
    expect(heading()).toBe('Copy recipients')
    expect(screen.getByText(/guest file uploads stay off/i)).toBeTruthy()
    expect(screen.getByText(/they need a guest link, and guest links are off/i)).toBeTruthy()
    expect(screen.getByText(/under System, Guest Access, choose Guest submission/)).toBeTruthy()
    expect(button('Finish')).toBeTruthy()
  })

  it('does not mention it when guest submission is on', async () => {
    serve(GUESTS_ON)
    const user = userEvent.setup()
    await opened()
    for (let i = 0; i < 5; i++) await user.click(button('Skip'))
    expect(heading()).toBe('Copy recipients')
    expect(screen.queryByText(/guest file uploads stay off/i)).toBeNull()
  })
})

// The copy-recipients step (design 3.2 and M11): it sits before guest file
// uploads, and the uploads step is shown when guest links of any kind are
// allowed, read from the stored settings plus the draft.
describe('AfterUpgrade.ccStepThenUploads', () => {
  async function toCopyStep(user: ReturnType<typeof userEvent.setup>) {
    for (let i = 0; i < 5; i++) await user.click(button('Skip'))
    expect(heading()).toBe('Copy recipients')
  }

  it('shows the uploads step after the copy step only when guest links are allowed', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    expect(button('Finish')).toBeTruthy()
    expect(screen.queryByRole('heading', { level: 2, name: 'Guest file uploads' })).toBeNull()
  })

  it('choosing Copy recipients only on that step brings the uploads step in, after it', async () => {
    const patch = serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    await user.click(screen.getByRole('radio', { name: 'Copy recipients only' }))
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { guest_submission_enabled: false, guest_cc_enabled: true })
    expect(await screen.findByRole('heading', { level: 2, name: 'Guest file uploads' })).toBeTruthy()
    expect(screen.getByText(/step 7 of 7/i)).toBeTruthy()
  })

  // S8: the copy step says where copied people's uploads are switched on.
  it('the copy step says where uploads from copied people are switched on', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    expect(screen.getByText(/uploads from copied people are a separate switch/i)).toBeTruthy()
    expect(screen.getByText(/turn on allow file uploads from copy recipients/i)).toBeTruthy()
  })

  // S8: in the uploads step, the guest's own switch is unavailable outside guest
  // submission, and the limits follow either upload switch (as in Admin).
  it.each([
    ['neither switch', {}, false],
    ['the copy uploads switch, with copy recipients on', { ticket_cc_enabled: true, ticket_cc_attachments_enabled: true }, true],
    ['the copy uploads switch, with copy recipients off', { ticket_cc_enabled: false, ticket_cc_attachments_enabled: true }, false],
  ])('in Copy recipients only the guest switch is unavailable, and the limits follow %s', async (_n, extra, limitsOn) => {
    serve({ ...UPGRADED, ...extra })
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    await user.click(screen.getByRole('radio', { name: 'Copy recipients only' }))
    await user.click(button('Next'))
    expect(await screen.findByRole('heading', { level: 2, name: 'Guest file uploads' })).toBeTruthy()
    expect((screen.getByLabelText('Guests may attach files') as HTMLInputElement).disabled).toBe(true)
    expect(screen.getByText(/available with guest submission/i)).toBeTruthy()
    expect((screen.getByRole('slider') as HTMLInputElement).disabled).toBe(!limitsOn)
    expect((screen.getByLabelText('Most files a guest can attach to one ticket') as HTMLInputElement).disabled).toBe(!limitsOn)
  })

  it('a stored guest submission shows the uploads step after the copy step', async () => {
    serve({ ...UPGRADED, guest_submission_enabled: true })
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    await user.click(button('Next'))
    expect(await screen.findByRole('heading', { level: 2, name: 'Guest file uploads' })).toBeTruthy()
  })

  // G7 r1 (S4.3): the wizard's copy step has an axe check.
  it('the copy step has no axe violations', async () => {
    serve(UPGRADED)
    const user = userEvent.setup()
    const { container } = renderWithQuery(<AfterUpgradePage />)
    await screen.findByRole('heading', { level: 2 })
    await toCopyStep(user)

    const result = await axe.run(container)
    expect(result.violations).toEqual([])
  })

  // The choice brings step 7 in, and Skip takes it out again: the copy step is
  // then the last one.
  it.each(['Copy recipients only', 'Guest submission'])('Skip after choosing %s on the copy step finishes the wizard', async (choice) => {
    const patch = serve(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    await user.click(screen.getByRole('radio', { name: choice }))
    await user.click(button('Skip'))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(patches(patch)).toEqual([{ post_upgrade_130_seen: true }])
  })

  it('Skip on the copy step leaves both keys and the uploads step as they were', async () => {
    const patch = serve({ ...UPGRADED, guest_cc_enabled: true })
    const user = userEvent.setup()
    await opened()
    await toCopyStep(user)
    await user.click(screen.getByRole('radio', { name: 'Off' }))
    await user.click(button('Skip'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { post_upgrade_130_seen: true })
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
  })
})


// The step after Staff API keys. Connections are off after an upgrade, so
// the box starts unticked and Skip keeps it off.
describe('the AI assistant connections step', () => {
  const POLICY_BAD = { connections_base_url: { usable: false, reason: 'BASE_URL must use https: plain http is accepted only for localhost' } }

  function serveWith(settings: Record<string, unknown>, policy: Record<string, unknown> = {}) {
    const patch = serve(settings)
    const base = vi.mocked(api.get).getMockImplementation()!
    vi.mocked(api.get).mockImplementation(((url: string, ...rest: unknown[]) =>
      url === '/admin/settings/policy' ? Promise.resolve({ data: { step_up: [], server_kept: [], ...policy } }) : (base as (u: string, ...r: unknown[]) => unknown)(url, ...rest)) as never)
    return patch
  }

  async function toStep(user: ReturnType<typeof userEvent.setup>) {
    for (let i = 0; i < 3; i++) await user.click(button('Skip'))
    expect(heading()).toBe('AI assistant connections')
  }
  const LABEL = 'Let people connect AI assistants with their own account'

  it('says it is off after an upgrade, shows today\u2019s setting and the box unticked', async () => {
    serveWith(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    const box = screen.getByLabelText(LABEL) as HTMLInputElement
    expect(box.type).toBe('checkbox')
    expect(box.checked).toBe(false)
    expect(screen.getByText(/currently: off/i)).toBeTruthy()
    expect(screen.getByText('Off by default after an upgrade; people cannot connect assistants until you turn this on.')).toBeTruthy()
    expect(screen.getByText(/People approve each assistant in the browser/)).toBeTruthy()
  })

  it('saves a ticked box as a boolean, alone', async () => {
    const patch = serveWith(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    await user.click(screen.getByLabelText(LABEL))
    await user.click(button('Next'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { mcp_connections_enabled: true })
    expect(await screen.findByRole('heading', { level: 2, name: 'Reset window for old passwords' })).toBeTruthy()
  })

  it('Skip leaves it off even after the box was ticked', async () => {
    const patch = serveWith(UPGRADED)
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    await user.click(screen.getByLabelText(LABEL))
    await user.click(button('Skip'))
    await screen.findByRole('heading', { level: 2, name: 'Reset window for old passwords' })
    expect(patch).not.toHaveBeenCalled()
  })

  it('reads on when it is already on', async () => {
    serveWith({ ...UPGRADED, mcp_connections_enabled: true })
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    expect((screen.getByLabelText(LABEL) as HTMLInputElement).checked).toBe(true)
    expect(screen.getByText(/currently: on/i)).toBeTruthy()
  })

  it('is disabled, with the reason, while BASE_URL is not usable', async () => {
    serveWith(UPGRADED, POLICY_BAD)
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    await waitFor(() => expect((screen.getByLabelText(LABEL) as HTMLInputElement).disabled).toBe(true))
    expect(screen.getByText(/BASE_URL must use https: plain http is accepted only for localhost/)).toBeTruthy()
  })

  it('is disabled, with the reason, while MCP itself is off', async () => {
    serveWith({ ...UPGRADED, mcp_enabled: false })
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    expect((screen.getByLabelText(LABEL) as HTMLInputElement).disabled).toBe(true)
    expect(screen.getByText(/Turn on .AI assistants may use this help desk. under System, Authentication, AI \/ MCP, first/)).toBeTruthy()
  })

  it('does not disable a box that is on, so it can be turned off', async () => {
    serveWith({ ...UPGRADED, mcp_connections_enabled: true }, POLICY_BAD)
    const user = userEvent.setup()
    await opened()
    await toStep(user)
    await waitFor(() => expect(screen.getByText(/BASE_URL must use https/)).toBeTruthy())
    expect((screen.getByLabelText(LABEL) as HTMLInputElement).disabled).toBe(false)
  })
})
