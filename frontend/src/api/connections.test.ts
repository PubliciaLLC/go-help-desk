import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import {
  disconnectAllConnections,
  disconnectAppEverywhere,
  disconnectMyConnection,
  disconnectMyConnections,
  disconnectUserConnection,
  disconnectUserConnections,
  listAllConnections,
  listMyConnections,
  listUserConnections,
} from './connections'
import { changePassword } from './auth'
import { revokeAllSessions } from './sessions'

// The calls of the connected-apps screens (H6). The one that matters most is
// "Disconnect everyone from this app": the server reads an absent or empty
// ?client= as "no app", which for DELETE /admin/connections is every
// connection there is. The client must therefore never send it without a real
// app id, whatever the page hands it.

const APP = '11111111-1111-4111-8111-111111111111'
const GRANT = '22222222-2222-4222-8222-222222222222'
const USER = '33333333-3333-4333-8333-333333333333'

afterEach(() => vi.restoreAllMocks())

function spies() {
  return {
    get: vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: {} } as never),
    del: vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 0 } } as never),
  }
}

describe('disconnectAppEverywhere: the id guard', () => {
  // Each of these is what a page could hold while a row is still loading, or
  // after a server answered without the field.
  const bad: [string, unknown][] = [
    ['undefined', undefined],
    ['null', null],
    ['an empty string', ''],
    ['spaces', '   '],
    ['the word undefined', 'undefined'],
    ['the word null', 'null'],
    ['not a uuid', 'claude'],
    ['a uuid with something after it', `${APP}&client=`],
    ['a uuid with a path in it', `${APP}/../..`],
    ['a number', 42],
    ['an object', { id: APP }],
  ]

  it.each(bad)('refuses %s before any request is made', async (_name, id) => {
    const { del, get } = spies()
    await expect(disconnectAppEverywhere(id as never)).rejects.toThrow()
    expect(del).not.toHaveBeenCalled()
    expect(get).not.toHaveBeenCalled()
  })

  it('sends the app id, and only the app id, as ?client=', async () => {
    const { del } = spies()
    await disconnectAppEverywhere(APP)
    expect(del).toHaveBeenCalledTimes(1)
    expect(del).toHaveBeenCalledWith('/admin/connections', { params: { client: APP } })
  })

  it('accepts an upper-case id, which a uuid may be written in', async () => {
    const { del } = spies()
    await disconnectAppEverywhere(APP.toUpperCase())
    expect(del).toHaveBeenCalledTimes(1)
  })
})

describe('disconnectAllConnections: the other call, by a name that cannot be mistaken', () => {
  it('sends no client at all', async () => {
    const { del } = spies()
    await disconnectAllConnections()
    expect(del).toHaveBeenCalledWith('/admin/connections')
  })

  it('answers how many it ended', async () => {
    vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 7 } } as never)
    expect(await disconnectAllConnections()).toEqual({ revoked: 7 })
  })
})

describe('the person disconnecting their own', () => {
  it('lists /me/connections', async () => {
    const { get } = spies()
    await listMyConnections()
    expect(get).toHaveBeenCalledWith('/me/connections')
  })

  it('disconnects one by its id, in the path', async () => {
    const { del } = spies()
    await disconnectMyConnection(GRANT)
    expect(del).toHaveBeenCalledWith(`/me/connections/${GRANT}`)
  })

  it.each([undefined, '', '..', 'x'])('refuses to disconnect one with the id %j', async (id) => {
    const { del } = spies()
    await expect(disconnectMyConnection(id as never)).rejects.toThrow()
    expect(del).not.toHaveBeenCalled()
  })

  it('disconnects all of their own with no id, and answers the count', async () => {
    const { del } = spies()
    del.mockResolvedValue({ data: { revoked: 3 } } as never)
    expect(await disconnectMyConnections()).toEqual({ revoked: 3 })
    expect(del).toHaveBeenCalledWith('/me/connections')
  })
})

describe('an administrator and one person', () => {
  it('lists the person under /admin/users/<id>/connections', async () => {
    const { get } = spies()
    await listUserConnections(USER)
    expect(get).toHaveBeenCalledWith(`/admin/users/${USER}/connections`)
  })

  it('disconnects one of theirs, the person and the connection both in the path', async () => {
    const { del } = spies()
    await disconnectUserConnection(USER, GRANT)
    expect(del).toHaveBeenCalledWith(`/admin/users/${USER}/connections/${GRANT}`)
  })

  it('disconnects all of theirs', async () => {
    const { del } = spies()
    await disconnectUserConnections(USER)
    expect(del).toHaveBeenCalledWith(`/admin/users/${USER}/connections`)
  })

  it.each([
    ['one: no person', () => disconnectUserConnection(undefined as never, GRANT)],
    ['one: no connection', () => disconnectUserConnection(USER, undefined as never)],
    ['all: no person', () => disconnectUserConnections(undefined as never)],
    ['all: an empty person', () => disconnectUserConnections('')],
  ])('refuses before any request: %s', async (_name, call) => {
    const { del } = spies()
    await expect(call()).rejects.toThrow()
    expect(del).not.toHaveBeenCalled()
  })
})

describe('the organisation-wide list', () => {
  it('sends the page and reads the total from X-Total-Count', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [{ id: GRANT }], headers: { 'x-total-count': '41' } } as never)
    const page = await listAllConnections({ limit: 25, offset: 50 })
    expect(get).toHaveBeenCalledWith('/admin/connections', { params: { limit: 25, offset: 50 } })
    expect(page.total).toBe(41)
    expect(page.items).toHaveLength(1)
  })

  it('narrows to one app only with a real id', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '0' } } as never)
    await listAllConnections({ client: APP })
    expect(get).toHaveBeenCalledWith('/admin/connections', { params: { client: APP } })
    await expect(listAllConnections({ client: '' })).rejects.toThrow()
  })

  it('falls back to the length of the page when the total is missing', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [{ id: GRANT }, { id: USER }], headers: {} } as never)
    expect((await listAllConnections({})).total).toBe(2)
  })
})

describe('the two ways a person ends their sessions or changes their password', () => {
  it('changePassword sends disconnect_apps only when it is asked to', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    await changePassword('a', 'b', true)
    expect(patch).toHaveBeenLastCalledWith('/me/password', { current_password: 'a', new_password: 'b', disconnect_apps: true })
    await changePassword('a', 'b', false)
    expect(patch).toHaveBeenLastCalledWith('/me/password', { current_password: 'a', new_password: 'b', disconnect_apps: false })
    await changePassword('a', 'b')
    const [, body] = patch.mock.calls.at(-1) as [string, object]
    expect(Object.keys(body).sort()).toEqual(['current_password', 'new_password'])
  })

  it('revokeAllSessions sends a body only when it is asked to', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    await revokeAllSessions({ disconnectApps: true })
    expect(post).toHaveBeenLastCalledWith('/me/sessions/revoke', { disconnect_apps: true })
    await revokeAllSessions({ disconnectApps: false })
    expect(post).toHaveBeenLastCalledWith('/me/sessions/revoke', { disconnect_apps: false })
    await revokeAllSessions()
    expect(post).toHaveBeenLastCalledWith('/me/sessions/revoke')
  })
})
