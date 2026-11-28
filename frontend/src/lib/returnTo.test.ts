import { afterEach, describe, expect, it } from 'vitest'
import { RETURN_TO_KEY, rememberReturnTo, safeReturnPath, takeReturnTo } from './returnTo'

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
