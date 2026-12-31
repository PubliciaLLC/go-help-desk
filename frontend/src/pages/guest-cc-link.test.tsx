import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { CC_LINK_KEY } from '@/lib/ccLink'
import type { User } from '@/api/types'

// WP-24. A copy reaches /g with its own link: it sees the notice and Remove me,
// a read-only copy gets no reply box, and an old link (one the copy was sent
// before it was converted) keeps its token in this tab until the sign-in
// round trip has redeemed it.

const m = vi.hoisted(() => ({
  getGuestTicket: vi.fn(),
  listGuestCCs: vi.fn(),
  removeGuestCC: vi.fn(),
  addGuestCC: vi.fn(),
  getSiteConfig: vi.fn(),
  getMe: vi.fn(),
  redeemCCLink: vi.fn(),
  openMfaCleanup: vi.fn(),
}))

vi.mock('@/api/guest', async (orig) => ({
  ...(await orig<typeof import('@/api/guest')>()),
  getGuestTicket: m.getGuestTicket,
  listGuestCCs: m.listGuestCCs,
  removeGuestCC: m.removeGuestCC,
  addGuestCC: m.addGuestCC,
}))
vi.mock('@/api/admin', async (orig) => ({
  ...(await orig<typeof import('@/api/admin')>()),
  getSiteConfig: m.getSiteConfig,
}))
vi.mock('@/api/auth', async (orig) => ({
  ...(await orig<typeof import('@/api/auth')>()),
  getMe: m.getMe,
}))
vi.mock('@/api/client', async (orig) => ({
  ...(await orig<typeof import('@/api/client')>()),
  redeemCCLink: m.redeemCCLink,
}))
vi.mock('@/lib/mfaCleanup', () => ({ openMfaCleanup: m.openMfaCleanup }))

import { GuestTicketViewPage } from './GuestTicketViewPage'
import { GuestLinkInvalid } from '@/api/guest'

const original = window.location
let assigned: string | undefined

// A location the test controls: the page reads its hash and pathname, and a
// redeemed ticket is sent to by assigning href.
function stubLocation(hash: string) {
  assigned = undefined
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: {
      pathname: '/g',
      search: '',
      hash,
      origin: 'http://localhost',
      get href() { return `http://localhost/g${hash}` },
      set href(v: string) { assigned = v },
      assign: (v: string) => { assigned = v },
    },
  })
}

function ticket() {
  return {
    tracking_number: 'GHD-2026-000042',
    subject: 'Printer jammed',
    description: 'again',
    status: 'In Progress',
    created_at: '2026-09-20T10:00:00Z',
    updated_at: '2026-09-20T10:00:00Z',
    replies: [],
  }
}

const USER: User = {
  id: 'u-1', email: 'someone@example.com', display_name: 'Someone', role: 'user', mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}

function axiosLike(status: number, message?: string) {
  return Object.assign(new Error('refused'), {
    isAxiosError: true, response: { status, data: message && { error: { code: 'refused', message } } },
  })
}

beforeEach(() => {
  sessionStorage.clear()
  for (const fn of Object.values(m)) fn.mockReset()
  m.getSiteConfig.mockResolvedValue({})
  m.listGuestCCs.mockRejectedValue(new Error('not a copy'))
  stubLocation('#cc-token')
})

afterEach(() => {
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
})

describe('GuestCC', () => {
  it('notice: a copy\'s own link says it was copied, and offers Remove me', async () => {
    stubLocation('#cc-token')
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'reply' }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove me' })).toBeTruthy())
    expect(document.body.textContent).toMatch(/copied on this ticket/i)
    // The reply box is the rich editor, which mounts after its chunk loads and
    // is labelled only once it has started: the notice can be on screen first.
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Add a reply' })).not.toBeNull())
  })

  it('notice: a read-only copy gets no reply box and no attach', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.getSiteConfig.mockResolvedValue({ guest_attachments_enabled: true, guest_attachment_max_bytes: 1000 })
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'read' }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove me' })).toBeTruthy())
    expect(screen.queryByRole('textbox', { name: 'Add a reply' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Send reply' })).toBeNull()
    // G7 r1 (M5): the attach control is absent, not merely refused by the server.
    expect(screen.queryByRole('button', { name: 'Add files' })).toBeNull()
    expect(document.body.textContent).toMatch(/can read/i)
  })

  // S8: a copy's own link offers Add files on ticket_cc_attachments_enabled, and
  // not on guest_attachments_enabled, which is the guest's own switch.
  it('uploads: a copy\'s link offers Add files when the copy uploads switch is on', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.getSiteConfig.mockResolvedValue({ guest_attachments_enabled: false, ticket_cc_attachments_enabled: true, guest_attachment_max_bytes: 5 * 1024 * 1024 })
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'reply' }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    expect(await screen.findByRole('button', { name: 'Add files' })).toBeTruthy()
  })

  it('uploads: a copy\'s link offers no Add files on guest_attachments_enabled alone', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.getSiteConfig.mockResolvedValue({ guest_attachments_enabled: true, ticket_cc_attachments_enabled: false, guest_attachment_max_bytes: 5 * 1024 * 1024 })
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'reply' }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove me' })).toBeTruthy())
    await waitFor(() => expect(m.getSiteConfig).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: 'Add files' })).toBeNull()
  })

  // R-nit 9: which switch applies is decided by the copy list, so until it answers
  // neither switch offers Add files (the server would refuse a copy's upload on
  // the guest switch alone). A refused list means a guest's own link.
  it('uploads: no Add files while the copy list has not answered, whichever switch is on', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.getSiteConfig.mockResolvedValue({ guest_attachments_enabled: true, ticket_cc_attachments_enabled: true, guest_attachment_max_bytes: 5 * 1024 * 1024 })
    m.listGuestCCs.mockReturnValue(new Promise(() => {}))
    renderWithQuery(<GuestTicketViewPage />)

    expect(await screen.findByText('Printer jammed')).toBeTruthy()
    await waitFor(() => expect(m.getSiteConfig).toHaveBeenCalled())
    await waitFor(() => expect(m.listGuestCCs).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: 'Add files' })).toBeNull()
  })

  it('uploads: a guest\'s own link offers Add files on guest_attachments_enabled once the list is refused', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.getSiteConfig.mockResolvedValue({ guest_attachments_enabled: true, ticket_cc_attachments_enabled: false, guest_attachment_max_bytes: 5 * 1024 * 1024 })
    renderWithQuery(<GuestTicketViewPage />)

    expect(await screen.findByRole('button', { name: 'Add files' })).toBeTruthy()
  })

  // G7 r1 (S4.3): the copy notice has an axe check, as WP-24 names.
  it('notice: the copy notice has no axe violations', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'reply' }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove me' })).toBeTruthy())
    const notice = document.getElementById('copy-notice')?.closest('section') as HTMLElement
    const result = await axe.run(notice)
    expect(result.violations).toEqual([])
  })

  it('notice: the guest\'s own link, which is not a copy, shows no notice', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-9', email: 'other@example.com', added_by: 'requester', removable: true }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Add a reply' })).not.toBeNull())
    expect(screen.queryByRole('button', { name: 'Remove me' })).toBeNull()
    expect(document.body.textContent).not.toMatch(/copied on this ticket/i)
  })

  it('notice: Remove me asks first, then removes the copy and says so', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'reply' }], total: 1 })
    m.removeGuestCC.mockResolvedValue(undefined)
    renderWithQuery(<GuestTicketViewPage />)
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'Remove me' }))
    expect(m.removeGuestCC).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Yes, remove me' }))

    await waitFor(() => expect(m.removeGuestCC).toHaveBeenCalledWith('cc-token', 'cc-1'))
    expect(await screen.findByRole('status')).toBeTruthy()
  })
})

// The guest's own link (CCR-2): the people in copy, and a box to add one.
describe('GuestCopies', () => {
  const mine = { id: 'cc-9', email: 'mine@example.com', added_by: 'requester', removable: true }
  const staffs = { id: 'cc-8', email: 'staffs@example.com', added_by: 'staff', removable: false }
  const box = () => screen.queryByLabelText('Email address to add')

  it('lists the copies, offers Remove for the guest\'s own only, and adds one', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValueOnce({ ccs: [staffs], total: 1 }).mockResolvedValue({ ccs: [staffs, mine], total: 2 })
    m.addGuestCC.mockResolvedValue({ ccs: [staffs, mine], total: 2 })
    m.removeGuestCC.mockResolvedValue(undefined)
    renderWithQuery(<GuestTicketViewPage />)
    const user = userEvent.setup()

    expect(await screen.findByText('staffs@example.com')).toBeTruthy()
    expect(screen.queryByRole('button', { name: /^Remove/ })).toBeNull()
    await user.type(box()!, ' mine@example.com ')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    expect(m.addGuestCC).toHaveBeenCalledWith('cc-token', ['mine@example.com'])

    await user.click(await screen.findByRole('button', { name: 'Remove mine@example.com' }))
    expect(m.removeGuestCC).toHaveBeenCalledWith('cc-token', 'cc-9')
    expect((box() as HTMLInputElement).value).toBe('')
    const result = await axe.run(document.getElementById('guest-copies')!.closest('section') as HTMLElement)
    expect(result.violations).toEqual([])
  })

  it('shows the server\'s reason for a refused address and keeps what was typed', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValue({ ccs: [], total: 0 })
    m.addGuestCC.mockRejectedValue(axiosLike(422, 'that address cannot be copied'))
    renderWithQuery(<GuestTicketViewPage />)
    const user = userEvent.setup()

    await user.type(await screen.findByLabelText('Email address to add'), 'no@example.com')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    expect((await screen.findByRole('alert')).textContent).toBe('that address cannot be copied')
    expect((box() as HTMLInputElement).value).toBe('no@example.com')
  })

  it('a closed ticket lists the copies without the box', async () => {
    m.getGuestTicket.mockResolvedValue({ ...ticket(), status: 'Closed' })
    m.listGuestCCs.mockResolvedValue({ ccs: [staffs], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)
    expect(await screen.findByText('staffs@example.com')).toBeTruthy()
    expect(box()).toBeNull()
  })

  it('a copy\'s link, and a guest\'s when copies are off, has no such section', async () => {
    m.getGuestTicket.mockResolvedValue(ticket())
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'cc-1', email: 'me@example.com', self: true, access: 'reply' }], total: 1 })
    const { unmount } = renderWithQuery(<GuestTicketViewPage />)
    await screen.findByRole('button', { name: 'Remove me' })
    expect(box()).toBeNull()
    unmount()

    m.listGuestCCs.mockClear().mockRejectedValue(axiosLike(404))
    renderWithQuery(<GuestTicketViewPage />)
    await screen.findByText('Printer jammed')
    await waitFor(() => expect(m.listGuestCCs).toHaveBeenCalled())
    expect(box()).toBeNull()
  })
})

describe('OldLink', () => {
  it('keepsTokenAcrossCleanup: a restricted session is sent to the cleanup screen and the stored link stays', async () => {
    stubLocation('')
    sessionStorage.setItem(CC_LINK_KEY, 'old-token')
    m.getMe.mockResolvedValue({ ...USER, mfa_cleanup_required: true })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(m.openMfaCleanup).toHaveBeenCalled())
    expect(m.redeemCCLink).not.toHaveBeenCalled()
    expect(sessionStorage.getItem(CC_LINK_KEY)).toBe('old-token')
  })

  it('keepsTokenAcrossCleanup: a refusal that asks for cleanup keeps the stored link', async () => {
    stubLocation('')
    sessionStorage.setItem(CC_LINK_KEY, 'old-token')
    m.getMe.mockResolvedValue(USER)
    m.redeemCCLink.mockRejectedValue(axiosLike(403))
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(m.redeemCCLink).toHaveBeenCalledWith('old-token'))
    expect(sessionStorage.getItem(CC_LINK_KEY)).toBe('old-token')
  })

  it('a signed-in person with a stored link is taken to the ticket it opens, and the link is forgotten', async () => {
    stubLocation('')
    sessionStorage.setItem(CC_LINK_KEY, 'old-token')
    m.getMe.mockResolvedValue(USER)
    m.redeemCCLink.mockResolvedValue({ ticket_id: 't-9' })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(assigned).toBe('/tickets/t-9'))
    expect(sessionStorage.getItem(CC_LINK_KEY)).toBeNull()
  })

  it('a stored link the server no longer answers for is forgotten and says so', async () => {
    stubLocation('')
    sessionStorage.setItem(CC_LINK_KEY, 'old-token')
    m.getMe.mockResolvedValue(USER)
    m.redeemCCLink.mockRejectedValue(axiosLike(404))
    renderWithQuery(<GuestTicketViewPage />)

    expect(await screen.findByText('This link no longer works.')).toBeTruthy()
    expect(sessionStorage.getItem(CC_LINK_KEY)).toBeNull()
  })

  it('a person who is not signed in keeps the stored link and sees the sign-in line', async () => {
    stubLocation('')
    sessionStorage.setItem(CC_LINK_KEY, 'old-token')
    m.getMe.mockRejectedValue(axiosLike(401))
    renderWithQuery(<GuestTicketViewPage />)

    expect(await screen.findByRole('link', { name: 'Sign in' })).toBeTruthy()
    expect(m.redeemCCLink).not.toHaveBeenCalled()
    expect(sessionStorage.getItem(CC_LINK_KEY)).toBe('old-token')
  })

  it('a dead link shows the sign-in line, and Sign in keeps the token for the round trip', async () => {
    m.getGuestTicket.mockRejectedValue(new GuestLinkInvalid())
    renderWithQuery(<GuestTicketViewPage />)

    const signIn = await screen.findByRole('link', { name: 'Sign in' })
    expect(signIn.getAttribute('href')).toBe('/login')
    expect(document.body.textContent).toMatch(/copied on this ticket/i)
    fireEvent.click(signIn)
    expect(sessionStorage.getItem(CC_LINK_KEY)).toBe('cc-token')
  })
})
