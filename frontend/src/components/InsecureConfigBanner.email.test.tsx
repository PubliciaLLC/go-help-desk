import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// #455, #456: email that is not set up, or not being delivered, is shown to
// administrators instead of failing silently.

const scanning = {
  policy: 'required',
  configured: true,
  reachable: true,
  effect: 'Attachments are scanned before being accepted.',
  policy_explicit: true,
  stale_off: false,
}

const healthy = {
  enabled: true,
  missing: [],
  signup_without_email: false,
  guest_submission_without_email: false,
  failing: false,
  failing_count: 0,
  last_error: '',
}

function mockWarnings(email?: unknown) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/security-warnings') {
      return Promise.resolve({
        data: { insecure_secrets: [], attachment_scanning: scanning, attachment_storage: { writable: true, problem: '' }, email },
      })
    }
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the email warning', () => {
  it('says email is not set up and which variable is missing', async () => {
    mockWarnings({ ...healthy, source: 'environment', enabled: false, missing: ['SMTP_FROM'], guest_submission_without_email: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const alert = await screen.findByRole('region', { name: 'Server notices' })
    const text = alert.textContent ?? ''
    expect(text).toMatch(/email is not set up/i)
    expect(text).toContain('SMTP_FROM')
    expect(text).not.toContain('SMTP_HOST')
  })

  it('names the screen, and no variable, when no mail server is set up', async () => {
    mockWarnings({ ...healthy, source: 'none', enabled: false, missing: ['SMTP_HOST', 'SMTP_FROM'], signup_without_email: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('no mail server is set up')
    expect(text).toContain('System → Email → Sending')
    expect(text).not.toContain('SMTP_')
  })

  it('says sending is switched off, and never prints an empty list', async () => {
    mockWarnings({ ...healthy, source: 'settings', enabled: false, missing: [], switched_off: true, signup_without_email: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('Email sending is switched off')
    expect(text).toContain('No email is sent. Switch it on under System → Email → Sending.')
    expect(text).toMatch(/self-service signup is on/i)
    expect(text).not.toMatch(/ is not set| are not set|docker\/\.env/)
  })

  it('a hidden notice returns when the reason changes', async () => {
    mockWarnings({ ...healthy, source: 'settings', enabled: false, missing: [], switched_off: true, signup_without_email: true })
    const first = renderWithQuery(<InsecureConfigBanner isAdmin />)
    await screen.findByRole('region', { name: 'Server notices' })
    fireEvent.click(screen.getByRole('button', { name: /details/i }))
    fireEvent.click(screen.getByRole('button', { name: /Hide for this session: Email sending is switched off/ }))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
    first.unmount()

    mockWarnings({ ...healthy, source: 'none', enabled: false, missing: [], signup_without_email: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const back = await screen.findByRole('region', { name: 'Server notices' })
    expect(back.textContent).toContain('Email is not set up')
  })

  it('warns that signup and guest submission are on while email is off', async () => {
    mockWarnings({
      ...healthy,
      enabled: false,
      missing: ['SMTP_HOST', 'SMTP_FROM'],
      signup_without_email: true,
      guest_submission_without_email: true,
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toMatch(/self-service signup is on/i)
    expect(text).toMatch(/guest submission is on/i)
    expect(text).toMatch(/no email can be sent/i)
  })

  it('stays quiet when email is off on purpose: nothing is on that needs it', async () => {
    mockWarnings({ ...healthy, enabled: false, missing: ['SMTP_HOST', 'SMTP_FROM'] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })

  it('names only the feature that is on', async () => {
    mockWarnings({ ...healthy, enabled: false, missing: ['SMTP_HOST', 'SMTP_FROM'], signup_without_email: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toMatch(/self-service signup is on/i)
    expect(text).not.toMatch(/guest submission is on/i)
  })

  it('shows failing deliveries with the newest error', async () => {
    mockWarnings({
      ...healthy,
      failing: true,
      failing_count: 3,
      last_error: 'SMTP server does not offer AUTH but SMTP_USER is set',
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toMatch(/email is not being delivered/i)
    expect(text).toContain('3')
    expect(text).toContain('SMTP server does not offer AUTH but SMTP_USER is set')
  })

  it('says nothing when email is configured and delivering', async () => {
    mockWarnings(healthy)
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })

  it('says nothing when the server predates the email field', async () => {
    mockWarnings(undefined)
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })
})

describe('mail that was given up on', () => {
  it('says where to send it again', async () => {
    mockWarnings({ ...healthy, failing: true, failing_count: 3, failed_count: 2, last_error: 'refused' })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('Send them again under System, Email.')
  })

  it('does not say so while every message is still being retried', async () => {
    mockWarnings({ ...healthy, failing: true, failing_count: 3, failed_count: 0, last_error: 'refused' })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).not.toContain('Send them again')
  })
})
