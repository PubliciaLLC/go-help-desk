import { describe, expect, it, beforeEach } from 'vitest'
import { RETURN_TO_KEY, peekReturnTo, storeReturnTo, takeReturnTo } from './returnTo'

beforeEach(() => sessionStorage.clear())

describe('ghd:return-to', () => {
  it('keeps the path and the query', () => {
    storeReturnTo('/admin/users?page=2')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/admin/users?page=2')
    expect(peekReturnTo()).toBe('/admin/users?page=2')
  })

  it('take reads it once', () => {
    storeReturnTo('/account')
    expect(takeReturnTo()).toBe('/account')
    expect(takeReturnTo()).toBeNull()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it.each(['https://evil.example/', '//evil.example/x', '/\\evil.example', 'account', '', '/login', '/login/reset', '/a\nb'])(
    'never stores or follows %j',
    (value) => {
      storeReturnTo(value)
      expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
      // A value that got in some other way is not followed either.
      sessionStorage.setItem(RETURN_TO_KEY, value)
      expect(peekReturnTo()).toBeNull()
      expect(takeReturnTo()).toBeNull()
    },
  )
})
