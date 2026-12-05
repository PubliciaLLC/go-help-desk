import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { api } from './client'
import { addPasskey, removePasskey } from './passkeys'
import { enrollMFAConfirm } from './auth'
import { endUnverifiedSessions } from './endUnverified'

// S1: the flags of a factor change are sent only when the person ticked them,
// and the answers the server gives back are returned typed.

const CHALLENGE = 'AQIDBA'
const USER_ID = 'BQYHCA'
const bytes = (...n: number[]) => new Uint8Array(n)

let create: ReturnType<typeof vi.fn>

beforeEach(() => {
  create = vi.fn().mockResolvedValue({
    id: 'Y3JlZC1pZA',
    rawId: bytes(9, 10).buffer,
    type: 'public-key',
    response: { clientDataJSON: bytes(11).buffer, attestationObject: bytes(13).buffer, getTransports: () => [] },
  })
  vi.stubGlobal('navigator', { ...navigator, credentials: { create, get: vi.fn() } })
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const startOptions = {
  data: { publicKey: { challenge: CHALLENGE, rp: {}, user: { id: USER_ID }, pubKeyCredParams: [] } },
}

// The start answers the options; the finish answers the 200 the server now gives.
function postMock(finish: unknown) {
  return vi.spyOn(api, 'post').mockImplementation(((url: string) =>
    Promise.resolve(url.startsWith('/me/passkeys/register/start') ? startOptions : finish)) as never)
}

describe('addPasskey', () => {
  it('sends no flag when the box is not ticked', async () => {
    const post = postMock({ data: { sessions_ended: 0 } })
    await addPasskey('Laptop')
    expect(post.mock.calls[1][0]).toBe('/me/passkeys/register/finish?name=Laptop')
  })

  it('sends disconnect_apps=true only when ticked, and never a sessions flag', async () => {
    const post = postMock({ data: { sessions_ended: 0 } })
    await addPasskey('Laptop', { disconnectApps: true })
    expect(post.mock.calls[1][0]).toBe('/me/passkeys/register/finish?name=Laptop&disconnect_apps=true')
    expect(post.mock.calls[1][0]).not.toContain('disconnect_other_sessions')
  })

  it('sends nothing for an explicit false', async () => {
    const post = postMock({ data: { sessions_ended: 0 } })
    await addPasskey('Laptop', { disconnectApps: false })
    expect(post.mock.calls[1][0]).toBe('/me/passkeys/register/finish?name=Laptop')
  })

  it('returns the sessions the first factor ended, from the 200 body', async () => {
    postMock({ data: { sessions_ended: 2 } })
    expect(await addPasskey('Laptop')).toEqual({ sessions_ended: 2 })
  })
})

describe('removePasskey', () => {
  it('sends no query when nothing is ticked, and returns the answer', async () => {
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { sessions_ended: 0, caller_restricted: false } } as never)
    const out = await removePasskey('pk-1')
    expect(del).toHaveBeenCalledWith('/me/passkeys/pk-1')
    expect(out).toEqual({ sessions_ended: 0, caller_restricted: false })
  })

  it('sends each flag only when true', async () => {
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { sessions_ended: 2, caller_restricted: false } } as never)
    await removePasskey('pk-1', { disconnectOtherSessions: true, disconnectApps: false })
    expect(del.mock.calls[0][0]).toBe('/me/passkeys/pk-1?disconnect_other_sessions=true')
    await removePasskey('pk-1', { disconnectOtherSessions: true, disconnectApps: true })
    expect(del.mock.calls[1][0]).toBe('/me/passkeys/pk-1?disconnect_other_sessions=true&disconnect_apps=true')
  })

  it('returns caller_restricted for a removal that restricted the caller', async () => {
    vi.spyOn(api, 'delete').mockResolvedValue({ data: { sessions_ended: 0, caller_restricted: true } } as never)
    expect((await removePasskey('pk-1')).caller_restricted).toBe(true)
  })

  it('returns the enrolment the caller owes when its last factor went, and the flags are absent otherwise', async () => {
    vi.spyOn(api, 'delete').mockResolvedValue({
      data: { sessions_ended: 1, caller_restricted: false, mfa_enrollment_needed: true },
    } as never)
    expect(await removePasskey('pk-1')).toEqual({ sessions_ended: 1, caller_restricted: false, mfa_enrollment_needed: true })
  })
})

describe('enrollMFAConfirm', () => {
  it('sends only the code when no box is ticked, as before', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { replaced: false, sessions_ended: 0, caller_restricted: false } } as never)
    await enrollMFAConfirm('123456')
    expect(post).toHaveBeenCalledWith('/me/mfa/enroll/confirm', { code: '123456' })
  })

  it('sends each flag only when true, and returns the answer', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { replaced: true, sessions_ended: 1, caller_restricted: false } } as never)
    const out = await enrollMFAConfirm('123456', { disconnectOtherSessions: true, disconnectApps: false })
    expect(post).toHaveBeenLastCalledWith('/me/mfa/enroll/confirm', { code: '123456', disconnect_other_sessions: true })
    expect(out).toEqual({ replaced: true, sessions_ended: 1, caller_restricted: false })
  })
})

describe('endUnverifiedSessions', () => {
  it('posts an empty body unless the apps box was ticked', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { sessions_ended: 3, connections_ended: 0, signed_out: false } } as never)
    const out = await endUnverifiedSessions({})
    expect(post).toHaveBeenCalledWith('/me/sessions/end-unverified', {})
    expect(out).toEqual({ sessions_ended: 3, connections_ended: 0, signed_out: false })
  })

  it('sends disconnect_apps true only when ticked', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { sessions_ended: 0, connections_ended: 2, signed_out: false } } as never)
    await endUnverifiedSessions({ disconnectApps: true })
    expect(post).toHaveBeenCalledWith('/me/sessions/end-unverified', { disconnect_apps: true })
  })
})
