import { describe, expect, it, vi, afterEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import axios from 'axios'
import { newIdempotencyKey, useIdempotencyKey, saveError } from './idempotencyKey'

afterEach(() => {
  vi.unstubAllGlobals()
})

// What the server accepts: 1 to 128 visible ASCII characters (0x21 to 0x7E).
const SERVER_FORM = /^[\x21-\x7E]{1,128}$/

describe('newIdempotencyKey', () => {
  it('is a value the server accepts, and a fresh one each time', () => {
    const a = newIdempotencyKey()
    const b = newIdempotencyKey()
    expect(a).toMatch(SERVER_FORM)
    expect(b).not.toBe(a)
  })

  // crypto.randomUUID needs a secure context; a help desk served over plain
  // http on an intranet name does not have one, and a form that throws on submit
  // is worse than no key.
  it('still makes a valid key where crypto.randomUUID does not exist', () => {
    vi.stubGlobal('crypto', { getRandomValues: (a: Uint8Array) => a.map((_, i) => (i * 37 + 11) & 0xff) })
    const k = newIdempotencyKey()
    expect(k).toMatch(SERVER_FORM)
    expect(k).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  })
})

describe('useIdempotencyKey', () => {
  it('gives the same key to the same request, so a resubmit is a retry', () => {
    const { result } = renderHook(() => useIdempotencyKey())
    const first = result.current.keyFor({ body: 'hello' })
    expect(result.current.keyFor({ body: 'hello' })).toBe(first)
  })

  it('gives a new key when the request changed, so an edit is a new request', () => {
    const { result } = renderHook(() => useIdempotencyKey())
    const first = result.current.keyFor({ body: 'hello' })
    const second = result.current.keyFor({ body: 'hello again' })
    expect(second).not.toBe(first)
    // and it is kept for that one
    expect(result.current.keyFor({ body: 'hello again' })).toBe(second)
  })

  it('renews after a success, so the same text sent later is a new ticket or reply', () => {
    const { result } = renderHook(() => useIdempotencyKey())
    const first = result.current.keyFor({ body: 'ok' })
    result.current.renew()
    expect(result.current.keyFor({ body: 'ok' })).not.toBe(first)
  })
})

describe('saveError', () => {
  function refusal(status: number, code: string, message: string) {
    return Object.assign(new axios.AxiosError('failed'), {
      response: { status, data: { error: { code, message } } },
    })
  }

  it('says it will not be sent twice for outcome_unknown', () => {
    expect(saveError(refusal(500, 'outcome_unknown', 'The change may have been saved.'))).toBe(
      'We could not confirm this was saved. Try again: it will not be sent twice.',
    )
  })

  it('leaves every other answer to the server message', () => {
    expect(saveError(refusal(422, 'validation', 'Subject is too long.'))).toBe('Subject is too long.')
  })
})
