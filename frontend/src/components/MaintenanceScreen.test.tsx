import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { MaintenanceScreen } from './MaintenanceScreen'

// #873: the open tab's full-screen state while the server waits for a secrets
// rotation. It says what the server's own page says, polls /health, reloads
// once /health says ok, and offers a button to check again.

const original = window.location
let reload: ReturnType<typeof vi.fn>
let health: Array<{ status: number; body: unknown } | 'down'>

beforeEach(() => {
  vi.useFakeTimers()
  reload = vi.fn()
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: { pathname: '/tickets', search: '', reload, href: 'http://localhost/tickets' },
  })
  health = []
  vi.stubGlobal('fetch', vi.fn(async () => {
    const next = health.shift() ?? { status: 503, body: { status: 'maintenance' } }
    if (next === 'down') throw new TypeError('offline')
    return new Response(JSON.stringify(next.body), { status: next.status })
  }))
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
})

describe('MaintenanceScreen', () => {
  it('says the same words as the server page, in a heading that takes focus', () => {
    render(<MaintenanceScreen />)
    const heading = screen.getByRole('heading', { name: 'Maintenance in progress' })
    expect(document.activeElement).toBe(heading)
    expect(screen.getByText(/being updated and will be back shortly/)).toBeTruthy()
    expect(screen.getByText(/You may need to sign in again/)).toBeTruthy()
  })

  it('has no link to sign in, and its only button checks again', () => {
    render(<MaintenanceScreen />)
    expect(screen.queryByRole('link')).toBeNull()
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual(['Check again'])
  })

  it('reloads the page when the person asks to check again', () => {
    render(<MaintenanceScreen />)
    fireEvent.click(screen.getByRole('button', { name: 'Check again' }))
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('checks /health after 15 seconds, then 30, then 60, and never more often than 60 while it is down', async () => {
    render(<MaintenanceScreen />)
    const checks = () => vi.mocked(fetch).mock.calls.length
    await act(async () => { await vi.advanceTimersByTimeAsync(14_999) })
    expect(checks()).toBe(0)
    await act(async () => { await vi.advanceTimersByTimeAsync(1) })
    expect(checks()).toBe(1)
    await act(async () => { await vi.advanceTimersByTimeAsync(30_000) })
    expect(checks()).toBe(2)
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000) })
    expect(checks()).toBe(3)
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000) })
    expect(checks()).toBe(4)
    expect(fetch).toHaveBeenCalledWith('/health', expect.objectContaining({ cache: 'no-store', credentials: 'omit' }))
  })

  it('reloads the page once /health says ok', async () => {
    health = [{ status: 503, body: { status: 'maintenance' } }, { status: 200, body: { status: 'ok' } }]
    render(<MaintenanceScreen />)
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000) })
    expect(reload).not.toHaveBeenCalled()
    await act(async () => { await vi.advanceTimersByTimeAsync(30_000) })
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('does not reload while the server is unreachable, and keeps checking', async () => {
    health = ['down', 'down']
    render(<MaintenanceScreen />)
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000) })
    await act(async () => { await vi.advanceTimersByTimeAsync(30_000) })
    expect(reload).not.toHaveBeenCalled()
    expect(vi.mocked(fetch).mock.calls.length).toBe(2)
  })

  it('does not say "still in maintenance" when the server is unreachable', async () => {
    health = ['down']
    render(<MaintenanceScreen />)
    const live = screen.getByRole('status')
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000) })
    expect(live.textContent).toBe('')
  })

  it('announces the wait politely once, after the first answer that says maintenance', async () => {
    render(<MaintenanceScreen />)
    const live = screen.getByRole('status')
    expect(live.textContent).toBe('')
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000) })
    expect(live.textContent).toBe('Still in maintenance. Checking again in 30 seconds.')
    await act(async () => { await vi.advanceTimersByTimeAsync(30_000) })
    expect(live.textContent).toBe('Still in maintenance. Checking again in 30 seconds.')
  })

  it('stops polling when it leaves the screen', async () => {
    const { unmount } = render(<MaintenanceScreen />)
    unmount()
    await act(async () => { await vi.advanceTimersByTimeAsync(120_000) })
    expect(fetch).not.toHaveBeenCalled()
  })
})
