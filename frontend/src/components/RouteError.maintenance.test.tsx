import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { act, render } from '@testing-library/react'
import { RouteError } from './RouteError'
import { maintenance } from '@/lib/maintenance'

// #873: a page that fails to load (a lazy chunk, usually) asks /health first.
// Only a "maintenance" answer moves the tab into the maintenance state.

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function probe(response: () => Promise<Response>) {
  vi.stubGlobal('fetch', vi.fn(response))
  const enter = vi.spyOn(maintenance, 'enter')
  render(<RouteError />)
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  return enter
}

it('enters the maintenance state when /health says maintenance', async () => {
  const enter = await probe(async () => new Response('{"status":"maintenance"}', { status: 503 }))
  expect(fetch).toHaveBeenCalledWith('/health', expect.objectContaining({ cache: 'no-store', credentials: 'omit' }))
  expect(enter).toHaveBeenCalledTimes(1)
})

it('stays on its own error when /health says ok', async () => {
  const enter = await probe(async () => new Response('{"status":"ok"}', { status: 200 }))
  expect(enter).not.toHaveBeenCalled()
})

it('stays on its own error when the server is down or unreachable', async () => {
  const enter = await probe(async () => { throw new TypeError('offline') })
  expect(enter).not.toHaveBeenCalled()
  const enter2 = await probe(async () => new Response('<html>bad gateway</html>', { status: 502 }))
  expect(enter2).not.toHaveBeenCalled()
})

it('does not ask /health on a token page, where the screen is not shown', async () => {
  window.history.replaceState({}, '', '/g')
  try {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"status":"maintenance"}', { status: 503 })))
    render(<RouteError />)
    await act(async () => { await vi.advanceTimersByTimeAsync(0) })
    expect(fetch).not.toHaveBeenCalled()
  } finally {
    window.history.replaceState({}, '', '/')
  }
})
