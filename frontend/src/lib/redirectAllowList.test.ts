import { describe, expect, it } from 'vitest'
import { MAX_ALLOW_LIST, SUGGESTED_ENTRIES, addEntry, classifyEntry } from './redirectAllowList'

// The four forms of an entry in "Only allow apps that return to"
// (mcp_connection_redirect_hosts, DESIGN). The server is the judge; this says
// what it will say, at once, and names the form so an administrator can see
// what an entry admits.

describe('classifyEntry: the four forms', () => {
  it.each([
    ['https://claude.ai/api/mcp/auth_callback', 'exact'],
    ['https://chatgpt.com/connector_platform_oauth_redirect', 'exact'],
    ['https://claude.ai/api/mcp/', 'prefix'],
    ['https://claude.ai/', 'prefix'],
    ['claude.ai', 'host'],
    ['Claude.AI', 'host'],
    ['sub.example.co.uk', 'host'],
    ['localhost', 'computer'],
    ['LocalHost', 'computer'],
    ['http://localhost/callback', 'exact'],
    ['http://127.0.0.1:8123/cb', 'exact'],
    ['http://[::1]/cb', 'exact'],
    ['http://localhost:3000/', 'prefix'],
    ['https://claude.ai:8443/cb', 'exact'],
  ])('%s is %s', (entry, kind) => {
    expect(classifyEntry(entry)).toEqual({ ok: true, kind })
  })
})

describe('classifyEntry: what is refused, with a reason', () => {
  it.each([
    ['', /empty|nothing/i],
    ['   ', /empty|nothing/i],
    ['claude.ai:8443', /without a port/i],
    ['http://claude.ai/cb', /https/i],
    ['ftp://claude.ai/cb', /https/i],
    ['https://claude.ai/cb#frag', /not a place/i],
    ['https://claude.ai/a b', /not a place/i],
    ['https://claude.ai\\cb', /not a place/i],
    ['https://user@claude.ai/cb', /not a place/i],
    ['https://', /not a place/i],
    ['https://claude.ai:/cb', /not a place/i],
    ['https://claude.ai:0/cb', /not a place/i],
    ['https://claude.ai:99999/cb', /not a place/i],
    ['https://cla%75de.ai/cb', /not a place/i],
    ['https://-x.example/cb', /not a place/i],
    ['not a host', /not a place/i],
    ['-bad.example', /not a place/i],
    ['a..b', /not a place/i],
    ['*.claude.ai', /not a place/i],
    ['claude.ai/path', /not a place/i],
    ['é.example', /not a place/i],
  ])('%j', (entry, reason) => {
    const r = classifyEntry(entry)
    expect(r.ok).toBe(false)
    if (!r.ok) expect(r.reason).toMatch(reason)
  })
})

describe('addEntry', () => {
  it('trims, lower-cases a bare host, and adds at the end', () => {
    expect(addEntry(['claude.ai'], '  ChatGPT.com ')).toEqual({ ok: true, list: ['claude.ai', 'chatgpt.com'] })
  })
  it('keeps the case of an address, which a path may depend on', () => {
    expect(addEntry([], 'https://Example.com/Auth/CB')).toEqual({ ok: true, list: ['https://Example.com/Auth/CB'] })
  })
  it('writes localhost in lower case', () => {
    expect(addEntry([], 'LOCALHOST')).toEqual({ ok: true, list: ['localhost'] })
  })
  it('refuses one already there, in any case for a host', () => {
    const r = addEntry(['claude.ai'], 'CLAUDE.ai')
    expect(r.ok).toBe(false)
    if (!r.ok) expect(r.reason).toMatch(/already/i)
  })
  it(`refuses a ${MAX_ALLOW_LIST + 1}th entry`, () => {
    const full = Array.from({ length: MAX_ALLOW_LIST }, (_, i) => `h${i}.example`)
    const r = addEntry(full, 'one-more.example')
    expect(r.ok).toBe(false)
    if (!r.ok) expect(r.reason).toMatch(/50/)
  })
  it('passes on the reason an entry is refused for', () => {
    const r = addEntry([], 'claude.ai:1')
    expect(r.ok).toBe(false)
    if (!r.ok) expect(r.reason).toMatch(/without a port/i)
  })
})

describe('SUGGESTED_ENTRIES', () => {
  it('are the ones DESIGN names, and each is a valid entry', () => {
    expect(SUGGESTED_ENTRIES.map((s) => s.entry)).toEqual([
      'https://claude.ai/api/mcp/auth_callback',
      'https://claude.com/api/mcp/auth_callback',
      'https://chatgpt.com/connector_platform_oauth_redirect',
      'localhost',
    ])
    for (const s of SUGGESTED_ENTRIES) expect(classifyEntry(s.entry).ok).toBe(true)
  })
})
