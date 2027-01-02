import { afterEach, describe, expect, it } from 'vitest'
import { RETURN_TO_AT_KEY, RETURN_TO_KEY, RETURN_TO_TTL_MS, forgetReturnTo, peekReturnTo, rememberReturnTo, safeReturnPath, takeReturnTo } from './returnTo'

const ORIGIN = 'https://help.example.com'

afterEach(() => sessionStorage.clear())

describe('safeReturnPath', () => {
  it.each([
    '/dashboard',
    '/connect?request=Zm9v-_bar',
    '/tickets?status=open&q=a%20b',
    '/',
  ])('accepts %j', (p) => {
    expect(safeReturnPath(p, ORIGIN)).toBe(p)
  })

  it.each([
    ['//evil.example', 'protocol-relative'],
    ['//evil.example/connect', 'protocol-relative with a path'],
    ['/\\evil.example', 'a backslash a browser reads as a slash'],
    ['/\\/evil.example', 'slash, backslash, slash'],
    ['/%09', 'an encoded tab'],
    ['/%0d%0a/evil.example', 'encoded line breaks'],
    ['/\t/evil.example', 'a raw tab a browser deletes, leaving //evil.example'],
    ['/\n/evil.example', 'a raw newline'],
    ['/a\u0000b', 'a NUL'],
    ['/\u007f', 'a raw DEL'],
    ['/a\u007fb', 'a raw DEL inside'],
    ['/%7f', 'an encoded DEL'],
    ['/%7F', 'an encoded DEL, upper case'],
    ['/%0A', 'an encoded newline, upper case'],
    ['/.//evil.example', 'dot segment that resolves to a protocol-relative path'],
    ['/a/..//evil.example', 'dot-dot that resolves to a protocol-relative path'],
    ['/login', 'the sign-in page, which would make a loop'],
    ['/login?error=x', 'the sign-in page with a query'],
    ['/login/reset', 'under the sign-in page'],
    ['/Login', 'the sign-in page in another case (the router matches case-insensitively)'],
    ['/LOGIN/x', 'under the sign-in page in capitals'],
    ['/a\nb', 'a raw newline inside'],
    ['https://evil.example/', 'another origin'],
    ['https://help.example.com/dashboard', 'an absolute address, even our own'],
    ['javascript:alert(1)', 'a script address'],
    ['dashboard', 'a relative path'],
    ['', 'nothing'],
  ])('refuses %j (%s)', (p) => {
    expect(safeReturnPath(p, ORIGIN)).toBeNull()
  })

  // A path that is only safe after resolution is returned resolved: what the
  // router pushes is what was checked, never the raw string.
  it('returns the resolved path, not the raw string', () => {
    expect(safeReturnPath('/a/./b/../c?x=1', ORIGIN)).toBe('/a/c?x=1')
  })

  // %2f%2f is not a slash to the URL parser, so it stays in a single segment:
  // the pathname does not start with //. Pinned so a change shows.
  it('keeps an encoded double slash inside one segment', () => {
    const r = safeReturnPath('/%2f%2fevil.example', ORIGIN)
    expect(r === null || !r.startsWith('//')).toBe(true)
    expect(r).toBe('/%2f%2fevil.example')
  })

  it.each([null, undefined, 3, {}])('refuses a non-string %j', (p) => {
    expect(safeReturnPath(p, ORIGIN)).toBeNull()
  })
})

describe('safeReturnPath: what stays accepted', () => {
  it.each(['/loginx', '/admin/login', '/logins'])('accepts %j, which is not the sign-in page', (p) => {
    expect(safeReturnPath(p, ORIGIN)).toBe(p)
  })
})

describe('rememberReturnTo', () => {
  it('keeps the path and the query, and the time it was kept', () => {
    rememberReturnTo('/admin/users?page=2')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/admin/users?page=2')
    expect(Number(sessionStorage.getItem(RETURN_TO_AT_KEY))).toBeGreaterThan(Date.now() - 5000)
    expect(peekReturnTo()).toBe('/admin/users?page=2')
  })

  it('keeps a query value that holds a question mark whole', () => {
    rememberReturnTo('/tickets?q=a?b&page=2')
    expect(takeReturnTo()).toBe('/tickets?q=a?b&page=2')
  })

  it.each(['https://evil.example/', '//evil.example/x', '/\\evil.example', 'account', '', '/login', '/Login', '/login/reset', '/a\nb', '/.//evil.example', '/%0d%0a'])(
    'never stores %j, and leaves what was there alone',
    (value) => {
      rememberReturnTo('/account')
      rememberReturnTo(value)
      expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/account')
    },
  )

  it('overwrites: the newest place wins, with a new time', () => {
    rememberReturnTo('/a')
    sessionStorage.setItem(RETURN_TO_AT_KEY, String(Date.now() - RETURN_TO_TTL_MS + 1000))
    rememberReturnTo('/b')
    expect(Number(sessionStorage.getItem(RETURN_TO_AT_KEY))).toBeGreaterThan(Date.now() - 5000)
    expect(takeReturnTo()).toBe('/b')
  })
})

describe('peekReturnTo', () => {
  it('reads without clearing', () => {
    rememberReturnTo('/account')
    expect(peekReturnTo()).toBe('/account')
    expect(peekReturnTo()).toBe('/account')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/account')
  })

  it.each(['https://evil.example/', '//evil.example/x', '/\\evil.example', 'account', '', '/login', '/LOGIN/x', '/a\nb', '/.//evil', '/%09/evil.example'])(
    'does not follow %j that got in some other way',
    (value) => {
      sessionStorage.setItem(RETURN_TO_KEY, value)
      expect(peekReturnTo()).toBeNull()
      expect(takeReturnTo()).toBeNull()
      expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    },
  )

  it('is null when nothing was kept', () => {
    expect(peekReturnTo()).toBeNull()
  })
})

describe('the lifetime of a remembered path', () => {
  it('is not followed after fifteen minutes, and is dropped', () => {
    rememberReturnTo('/admin/users')
    sessionStorage.setItem(RETURN_TO_AT_KEY, String(Date.now() - RETURN_TO_TTL_MS - 1000))
    expect(peekReturnTo()).toBeNull()
    expect(takeReturnTo()).toBeNull()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    expect(sessionStorage.getItem(RETURN_TO_AT_KEY)).toBeNull()
  })

  it('is followed just inside it', () => {
    rememberReturnTo('/admin/users')
    sessionStorage.setItem(RETURN_TO_AT_KEY, String(Date.now() - RETURN_TO_TTL_MS + 60_000))
    expect(takeReturnTo()).toBe('/admin/users')
  })

  it('is fifteen minutes', () => {
    expect(RETURN_TO_TTL_MS).toBe(15 * 60 * 1000)
  })

  it('does not trust a time that is not a number', () => {
    sessionStorage.setItem(RETURN_TO_KEY, '/account')
    sessionStorage.setItem(RETURN_TO_AT_KEY, 'soon')
    expect(peekReturnTo()).toBeNull()
  })

  it('follows a path that has no time at all (written by the consent flow before a time was kept)', () => {
    sessionStorage.setItem(RETURN_TO_KEY, '/connect?request=abc')
    expect(takeReturnTo()).toBe('/connect?request=abc')
  })
})

describe('forgetReturnTo', () => {
  it('clears the path and its time', () => {
    rememberReturnTo('/account')
    forgetReturnTo()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    expect(sessionStorage.getItem(RETURN_TO_AT_KEY)).toBeNull()
    expect(peekReturnTo()).toBeNull()
  })
})

describe('takeReturnTo', () => {
  it('reads and clears', () => {
    rememberReturnTo('/connect?request=abc')
    expect(takeReturnTo()).toBe('/connect?request=abc')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    expect(takeReturnTo()).toBeNull()
  })

  it('clears an unsafe value and answers null', () => {
    sessionStorage.setItem(RETURN_TO_KEY, '//evil.example')
    expect(takeReturnTo()).toBeNull()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('answers null when nothing was stored', () => {
    expect(takeReturnTo()).toBeNull()
  })
})
