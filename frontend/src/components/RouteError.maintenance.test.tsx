import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { act, render } from '@testing-library/react'
import { RouteError } from './RouteError'
import { maintenance } from '@/lib/maintenance'

// #873: a page that fails to load (a lazy chunk, usually) while the server is in
// maintenance asks /health first. Then the tab shows the maintenance state, not
// "could not be loaded".

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('enters the maintenance state when /health says maintenance', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{"status":"maintenance"}', { status: 503 })))
  const enter = vi.spyOn(maintenance, 'enter')
  render(<RouteError />)
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(fetch).toHaveBeenCalledWith('/health', { cache: 'no-store', credentials: 'omit' })
  expect(enter).toHaveBeenCalledTimes(1)
  enter.mockRestore()
})

it('stays on its own error when /health says ok', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{"status":"ok"}', { status: 200 })))
  const enter = vi.spyOn(maintenance, 'enter')
  render(<RouteError />)
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(enter).not.toHaveBeenCalled()
  enter.mockRestore()
})
