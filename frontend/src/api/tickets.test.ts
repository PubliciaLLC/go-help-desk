import { describe, expect, it, vi, beforeEach } from 'vitest'
import { api } from './client'
import { addReply, createTicket, listTickets, lookupRequesters, updateTicket, duplicateResolutionNotes } from './tickets'

// tickets.ts is mostly thin wrappers, and those are deliberately not tested —
// asserting that `api.get` gets called proves nothing. What is covered here is
// the small amount of real behaviour: the empty-list guard, the camelCase to
// snake_case payload mapping, and the explicit-null handling that
// decides whether a field is cleared or left alone.

beforeEach(() => {
  vi.restoreAllMocks()
})

describe('listTickets', () => {
  // The Go handlers return JSON null for an empty result in places rather than
  // []. Without the `?? []` guard the caller does data.map(...) on null and the
  // page throws, so this is load-bearing rather than defensive habit.
  it('returns an empty array when the server sends null', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: null })
    await expect(listTickets()).resolves.toEqual([])
  })

  it('returns an empty array when the server sends an empty array', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [] })
    await expect(listTickets()).resolves.toEqual([])
  })

  it('passes filters through as query params', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [] })
    await listTickets({ scope: 'mine', q: 'printer' })

    expect(get).toHaveBeenCalledWith('/tickets', { params: { scope: 'mine', q: 'printer' } })
  })

  it('sends no params object contents when called with nothing', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [] })
    await listTickets()

    expect(get).toHaveBeenCalledWith('/tickets', { params: undefined })
  })
})

describe('addReply', () => {
  // The defaults decide whether a customer is emailed and whether a note is
  // visible to them. Both are easy to invert by accident and neither fails
  // loudly: a wrong `internal` default leaks staff notes to the reporter.
  it('defaults to a public reply that notifies the customer', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await addReply('t-1', 'Have you tried restarting it?')

    expect(post).toHaveBeenCalledWith('/tickets/t-1/replies', {
      body: 'Have you tried restarting it?',
      internal: false,
      notify_customer: true,
      format: 'markdown',
    })
  })

  // #443: the editor writes Markdown, and the server's default for a REST
  // client that says nothing is plain. So the web app says it, every time.
  it('always sends format "markdown"', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await addReply('t-1', 'x', true, false)
    expect(post.mock.calls[0][1]).toHaveProperty('format', 'markdown')
  })

  it('maps notifyCustomer to notify_customer', async () => {
    // The server reads notify_customer. A camelCase key would be ignored
    // silently and the server default would apply instead.
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await addReply('t-1', 'Internal note', true, false)

    const [, payload] = post.mock.calls[0]
    expect(payload).toHaveProperty('notify_customer', false)
    expect(payload).not.toHaveProperty('notifyCustomer')
    expect(payload).toHaveProperty('internal', true)
  })
})

describe('createTicket', () => {
  it('always sends format "markdown" with the description (#443)', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await createTicket({ subject: 's', description: '**d**', category_id: 'c' })
    expect(post).toHaveBeenCalledWith('/tickets', expect.objectContaining({ description: '**d**', format: 'markdown' }))
  })
})

// B2 (Idempotency-Key): the web app sends the key it is given as a header, and
// sends nothing extra when it is given none, so every older call is unchanged.
describe('the Idempotency-Key header', () => {
  it('createTicket sends the Idempotency-Key it is given', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await createTicket({ subject: 's', description: 'd', category_id: 'c' }, 'key-create-1')
    expect(post).toHaveBeenCalledWith('/tickets', expect.anything(), {
      headers: { 'Idempotency-Key': 'key-create-1' },
    })
  })

  it('addReply sends the Idempotency-Key it is given', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await addReply('t-1', 'x', false, true, 'key-reply-1')
    expect(post).toHaveBeenCalledWith('/tickets/t-1/replies', expect.anything(), {
      headers: { 'Idempotency-Key': 'key-reply-1' },
    })
  })

  it('the key is a header, never part of the body the server hashes', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await createTicket({ subject: 's', description: 'd', category_id: 'c' }, 'k')
    await addReply('t-1', 'x', false, true, 'k')
    for (const call of post.mock.calls) {
      expect(JSON.stringify(call[1])).not.toContain('idempotency')
    }
  })

  it('sends no third argument when there is no key', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await createTicket({ subject: 's', description: 'd', category_id: 'c' })
    await addReply('t-1', 'x')
    expect(post.mock.calls[0]).toHaveLength(2)
    expect(post.mock.calls[1]).toHaveLength(2)
  })
})

describe('updateTicket', () => {
  // type_id and item_id are `string | null`, and an explicit null must survive
  // serialisation so a field can be cleared. If the client dropped nulls,
  // clearing a ticket's type
  // would appear to work and silently do nothing.
  it('preserves an explicit null so a field can be cleared', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    await updateTicket('t-1', { type_id: null, item_id: null })

    const [, payload] = patch.mock.calls[0]
    expect(payload).toHaveProperty('type_id', null)
    expect(payload).toHaveProperty('item_id', null)
    // NOTE: this pins the CLIENT only. The server decodes these into
    // *uuid.UUID, where JSON null and an absent key are indistinguishable —
    // both arrive as nil — so "omitted leaves it alone" is NOT a guarantee the
    // API provides today. The panel always sends all three keys, so nothing is
    // broken; do not build on the omitted-means-keep reading without fixing
    // the server first. See issue #107.
  })

  it('sends only the fields it was given', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    await updateTicket('t-1', { status_id: 's-9' })

    expect(patch).toHaveBeenCalledWith('/tickets/t-1', { status_id: 's-9' })
  })

  it('targets the ticket by id in the path', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    await updateTicket('abc-123', { status_id: 's-1' })

    expect(patch.mock.calls[0][0]).toBe('/tickets/abc-123')
  })
})

describe('duplicateResolutionNotes', () => {
  // This is the template generator for duplicate resolution notes. It formats
  // the target tracking number into the default resolution text shown to the user
  // when creating a duplicate link with automatic resolution.
  it('formats the template with the target tracking number', () => {
    const result = duplicateResolutionNotes('GHD-2026-000001')
    expect(result).toBe('Duplicate of GHD-2026-000001')
  })

  it('handles different tracking number formats', () => {
    expect(duplicateResolutionNotes('TKT-100')).toBe('Duplicate of TKT-100')
    expect(duplicateResolutionNotes('ISSUE-2024-999')).toBe('Duplicate of ISSUE-2024-999')
  })

  it('produces the exact format expected by addDuplicateLinkAndResolve', () => {
    // This test pins the exact format so changes to the template are visible
    const trackingNumber = 'GHD-2026-000042'
    const notes = duplicateResolutionNotes(trackingNumber)
    expect(notes).toMatch(/^Duplicate of GHD-2026-000042$/)
  })
})

describe('lookupRequesters', () => {
  it('sends the query as q and returns the hits', async () => {
    const hits = [{ id: 'u-1', display_name: 'Ada', email: 'ada@example.com' }]
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: hits })

    await expect(lookupRequesters('ada')).resolves.toEqual(hits)
    expect(get).toHaveBeenCalledWith('/users/lookup', { params: { q: 'ada' } })
  })

  it('returns an empty array when the server sends null', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: null })
    await expect(lookupRequesters('ada')).resolves.toEqual([])
  })
})
