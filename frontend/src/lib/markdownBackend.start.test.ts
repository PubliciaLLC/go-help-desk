import { afterEach, expect, it, vi } from 'vitest'

// The real backend, with a worker that never says it is ready: it has ten
// seconds to start. The path is spelled so as to reach the file the tests
// otherwise replace with the in-thread one.

const terminate = vi.hoisted(() => vi.fn())
vi.mock('./markdown.worker?worker', () => ({
  default: class {
    onmessage = null
    onerror = null
    postMessage() {}
    terminate = terminate
  },
}))

import { runFormat } from './markdownBackend.ts'

afterEach(() => vi.useRealTimers())

it('gives a worker ten seconds to start, then shows the post as written', async () => {
  vi.useFakeTimers()
  const done = vi.fn()
  void runFormat('x').then(done)
  await vi.advanceTimersByTimeAsync(9_999)
  expect(done).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(done).toHaveBeenCalledWith({ ok: false, reason: 'unavailable' })
  expect(terminate).toHaveBeenCalledTimes(1)
})
