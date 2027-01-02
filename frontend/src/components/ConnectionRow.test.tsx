import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ConnectionRow } from './ConnectionRow'
import type { ConnectionView } from '@/api/types'

const base: ConnectionView = {
  id: '11111111-1111-4111-8111-111111111111',
  client_name: 'Claude',
  redirect: { kind: 'web', host: 'claude.ai' },
  scopes: ['tickets:read', 'tickets:write'],
  created_at: '2026-01-02T10:00:00Z',
  expires_at: '2026-04-02T10:00:00Z',
  last_used_at: null,
}

describe('ConnectionRow', () => {
  it('says what the app is, where it returns, what it may do and when', () => {
    render(<ul><ConnectionRow c={base} onDisconnect={() => {}} /></ul>)
    const li = screen.getByRole('listitem')
    expect(li.textContent).toContain('Claude')
    expect(li.textContent).toContain('Returns to claude.ai')
    expect(li.textContent).toContain('Read and write')
    expect(li.textContent).toMatch(/Last used never/)
  })

  it('the button names the app, and calls back', async () => {
    const onDisconnect = vi.fn()
    render(<ul><ConnectionRow c={base} onDisconnect={onDisconnect} /></ul>)
    await userEvent.click(screen.getByRole('button', { name: 'Disconnect Claude' }))
    expect(onDisconnect).toHaveBeenCalledTimes(1)
  })

  it('an app with no name is said to have none, and the button does not name a blank', () => {
    render(<ul><ConnectionRow c={{ ...base, client_name: '  ' }} onDisconnect={() => {}} /></ul>)
    expect(screen.getByText('An app that did not give a name')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Disconnect this app' })).toBeTruthy()
  })

  it('shows what an app called itself as text', () => {
    const { container } = render(<ul><ConnectionRow c={{ ...base, client_name: '<script>alert(1)</script>' }} onDisconnect={() => {}} /></ul>)
    expect(container.querySelector('script')).toBeNull()
    expect(screen.getByText('<script>alert(1)</script>')).toBeTruthy()
  })

  it('shows the extra content under the dates', () => {
    render(<ul><ConnectionRow c={base} onDisconnect={() => {}} extra={<p>extra here</p>} /></ul>)
    expect(screen.getByText('extra here')).toBeTruthy()
  })
})
