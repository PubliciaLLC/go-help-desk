import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { AxiosError, AxiosHeaders, type InternalAxiosRequestConfig } from 'axios'
import { api, rotationCount } from './client'
import { reauth } from '@/lib/reauth'

// H1/H2 step-up. A 403 `reauth_required` opens the dialog once and, when the
// person proves who they are, sends the refused request again, once. Every proof
// rotates the session id, so a request that was already in flight with the old
// cookie answers 401 and is not a sign-out.

type Answer = { status: number; data?: unknown; headers?: Record<string, string> }
type Handler = (config: InternalAxiosRequestConfig, call: number) => Answer | Promise<Answer>

let calls: InternalAxiosRequestConfig[]
let assigned: string | undefined
const original = window.location
const originalAdapter = api.defaults.adapter

function serve(handler: Handler) {
  api.defaults.adapter = async (config) => {
    calls.push(config)
    const answer = await handler(config, calls.length)
    const response = { data: answer.data ?? {}, status: answer.status, statusText: '', headers: answer.headers ?? {}, config }
    if (answer.status >= 400) {
      throw new AxiosError('failed', String(answer.status), config, null, response as never)
    }
    return response as never
  }
}

const refused = (code: string, message = 'Confirm it\'s you to continue.'): Answer =>
  ({ status: 403, data: { error: { code, message } } })

beforeEach(() => {
  calls = []
  assigned = undefined
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: {
      pathname: '/account',
      get href() { return 'http://localhost/account' },
      set href(v: string) { assigned = v },
    },
  })
})

afterEach(() => {
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
  api.defaults.adapter = originalAdapter
  if (reauth.isOpen()) reauth.settle(false)
})

const tick = () => new Promise((r) => setTimeout(r, 0))

describe('403 reauth_required', () => {
  // The caller cannot always know: clearing one account's binding needs a local
  // proof only when the link is at an earlier provider, which the server knows.
  it('asks for a local proof when the refusal says only one will do', async () => {
    serve((_c, n) => (n === 1 ? { ...refused('reauth_required'), headers: { 'x-reauth-proof': 'local' } } : { status: 204 }))
    const done = api.delete('/admin/users/u-2/sso-binding')
    await tick()
    expect(reauth.isLocal()).toBe(true)
    reauth.settle(true)
    await done
    expect(calls).toHaveLength(2)
  })

  it('opens the dialog, and sends the request again once the person has proved it', async () => {
    serve((_c, n) => (n === 1 ? refused('reauth_required') : { status: 201, data: { ok: true } }))
    const done = api.post('/me/api-keys', { name: 'x' })
    await tick()
    expect(reauth.isOpen()).toBe(true)
    expect(calls).toHaveLength(1)

    reauth.settle(true)
    const res = await done
    expect(res.data).toEqual({ ok: true })
    expect(calls).toHaveLength(2)
    expect(calls[1].url).toBe('/me/api-keys')
    expect(JSON.parse(calls[1].data as string)).toEqual({ name: 'x' })
  })

  it('gives the page the original refusal when the person cancels', async () => {
    serve(() => refused('reauth_required'))
    const done = api.post('/me/api-keys', { name: 'x' })
    await tick()
    reauth.settle(false)
    await expect(done).rejects.toMatchObject({ response: { status: 403, data: { error: { code: 'reauth_required' } } } })
    expect(calls).toHaveLength(1)
  })

  it('shares one dialog between requests refused at once, and sends both again', async () => {
    serve((c, n) => (n <= 2 ? refused('reauth_required') : { status: 200, data: { url: c.url } }))
    const opened = vi.fn()
    const off = reauth.subscribe(() => reauth.isOpen() && opened())
    const a = api.post('/a', {})
    const b = api.post('/b', {})
    await tick()
    reauth.settle(true)
    const [ra, rb] = await Promise.all([a, b])
    off()
    expect(opened).toHaveBeenCalledTimes(1)
    expect([ra.data, rb.data]).toEqual([{ url: '/a' }, { url: '/b' }])
    expect(calls).toHaveLength(4)
  })

  it('asks only once for one request: a second refusal after the retry is the answer', async () => {
    serve(() => refused('reauth_required'))
    const done = api.post('/me/api-keys', {})
    await tick()
    reauth.settle(true)
    await expect(done).rejects.toMatchObject({ response: { status: 403 } })
    expect(calls).toHaveLength(2)
    expect(reauth.isOpen()).toBe(false)
  })

  it('does not open the dialog for the calls that prove it, which would wait on themselves', async () => {
    serve(() => refused('reauth_required'))
    await expect(api.post('/me/reauth', { password: 'x' })).rejects.toBeDefined()
    expect(reauth.isOpen()).toBe(false)
    expect(calls).toHaveLength(1)
  })

  it('leaves other 403s alone', async () => {
    serve(() => refused('forbidden', 'no'))
    await expect(api.get('/x')).rejects.toBeDefined()
    expect(reauth.isOpen()).toBe(false)
    expect(calls).toHaveLength(1)
  })

  it('sends a multipart body again unchanged', async () => {
    serve((_c, n) => (n === 1 ? refused('reauth_required') : { status: 201 }))
    const form = new FormData()
    form.append('file', new Blob(['hello']), 'a.txt')
    // The callers set the content type, as admin.ts and tickets.ts do.
    const done = api.post('/admin/settings/logo', form, { headers: { 'Content-Type': 'multipart/form-data' } })
    await tick()
    reauth.settle(true)
    await done
    expect(calls[1].data).toBe(form)
  })
})

describe('403 reauth_required that arrives after a proof', () => {
  // The request was sent while the session was stale; the person has proved
  // since, and the refusal is only now delivered. Asking again would be a second
  // dialog for something they just answered.
  it('is sent again without a second dialog', async () => {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    let first = true
    serve(async (c) => {
      if (c.url === '/me/reauth') return { status: 204 }
      if (first) { first = false; await gate; return refused('reauth_required') }
      return { status: 201, data: { ok: true } }
    })
    const opened = vi.fn()
    const off = reauth.subscribe(() => reauth.isOpen() && opened())
    const done = api.post('/me/api-keys', { name: 'x' })
    await tick()
    await api.post('/me/reauth', { password: 'pw' })
    release()
    const res = await done
    off()
    expect(res.data).toEqual({ ok: true })
    expect(opened).not.toHaveBeenCalled()
    expect(calls.filter((c) => c.url === '/me/api-keys')).toHaveLength(2)
  })

  it('still asks, once, when the resend is refused as well', async () => {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    let keyCalls = 0
    serve(async (c) => {
      if (c.url === '/me/reauth') return { status: 204 }
      keyCalls++
      if (keyCalls === 1) await gate
      return keyCalls <= 2 ? refused('reauth_required') : { status: 201, data: { ok: true } }
    })
    const done = api.post('/me/api-keys', {})
    await tick()
    await api.post('/me/reauth', { password: 'pw' })
    release()
    await tick()
    await tick()
    expect(reauth.isOpen()).toBe(true)
    reauth.settle(true)
    await expect(done).resolves.toMatchObject({ data: { ok: true } })
    expect(keyCalls).toBe(3)
  })

  it('opens the dialog for a refusal of a request sent after the proof', async () => {
    serve(async (c) => (c.url === '/me/reauth' ? { status: 204 } : refused('reauth_required')))
    await api.post('/me/reauth', { password: 'pw' })
    const done = api.post('/me/api-keys', {})
    await tick()
    expect(reauth.isOpen()).toBe(true)
    reauth.settle(false)
    await expect(done).rejects.toBeDefined()
  })
})

describe('passkey_suspect', () => {
  // The server has ended every session the account holds. The sign-in page is
  // where the person goes, and the explanation has to survive the trip.
  it('is not sent again, and the sign-in page is told why', async () => {
    serve(async () => ({ status: 401, data: { error: { code: 'passkey_suspect', message: 'copied' } } }))
    await expect(api.post('/auth/local/passkey/finish', {})).rejects.toBeDefined()
    expect(calls).toHaveLength(1)
    expect(assigned).toBe('/login?error=passkey_suspect')
  })

  it('goes to the plain sign-in page for any other 401', async () => {
    serve(async () => ({ status: 401, data: { error: { code: 'unauthorized', message: 'no' } } }))
    await expect(api.get('/tickets')).rejects.toBeDefined()
    expect(assigned).toBe('/login')
  })
})

describe('401 after a proof', () => {
  const unauthorized: Answer = { status: 401, data: { error: { code: 'unauthorized', message: 'Sign in' } } }

  it('is retried once when the request was sent before a proof resolved, and is not a sign-out', async () => {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    serve(async (c, n) => {
      if (c.url === '/me/reauth') return { status: 204 }
      if (n === 1) { await gate; return unauthorized } // the poll, sent with the old cookie
      return { status: 200, data: { tickets: [] } }
    })
    const poll = api.get('/tickets')
    await tick()
    await api.post('/me/reauth', { password: 'pw' }) // rotates the session id
    release()
    const res = await poll
    expect(res.data).toEqual({ tickets: [] })
    expect(assigned).toBeUndefined()
    expect(calls.filter((c) => c.url === '/tickets')).toHaveLength(2)
  })

  // Every call that rotates the session id, which is every step of every proof
  // and every step-up route that rewrites the session. The method matters for
  // /me/password: the page reads nothing there, but only PATCH rotates.
  const ROTATING: Array<[string, string]> = [
    ['post', '/me/reauth'],
    ['post', '/auth/local/mfa/verify'],
    ['post', '/auth/local/passkey/start'],
    ['post', '/auth/local/passkey/finish'],
    ['patch', '/me/password'],
    ['post', '/me/mfa/enroll'],
    ['post', '/me/mfa/enroll/confirm'],
    ['post', '/me/passkeys/register/start'],
    ['post', '/me/passkeys/register/finish'],
    ['post', '/me/passkeys/register/finish?name=Laptop'],
    ['delete', '/me/passkeys/0b6f1c2e-5d3a-4c7b-9e1f-2a8d4b6c7e90'],
  ]

  async function pollAcross(call: () => Promise<unknown>, pollUrl = '/tickets') {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    let polls = 0
    serve(async (c, n) => {
      if (c.url === pollUrl) {
        polls++
        if (polls === 1) { await gate; return unauthorized } // sent with the old cookie
        return { status: 200, data: { tickets: [] } }
      }
      return rotationAnswer(c, n)
    })
    const poll = api.get(pollUrl)
    await tick()
    await call().catch(() => {})
    release()
    return { poll, polls: () => polls }
  }
  let rotationAnswer: Handler = () => ({ status: 204 })

  it.each(ROTATING)('counts %s %s as a rotation', async (method, path) => {
    rotationAnswer = () => ({ status: 204 })
    const { poll, polls } = await pollAcross(() => api.request({ method, url: path, data: {} }))
    await expect(poll).resolves.toMatchObject({ data: { tickets: [] } })
    expect(polls()).toBe(2)
    expect(assigned).toBeUndefined()
  })

  // A refused passkey finish still took the challenge, and the server rewrites
  // the session before it gives the verdict.
  it.each(ROTATING)('counts %s %s as a rotation when it is refused too', async (method, path) => {
    rotationAnswer = () => ({ status: 400, data: { error: { code: 'assertion_refused', message: 'no' } } })
    const { poll, polls } = await pollAcross(() => api.request({ method, url: path, data: {} }))
    await expect(poll).resolves.toMatchObject({ data: { tickets: [] } })
    expect(polls()).toBe(2)
    expect(assigned).toBeUndefined()
  })

  it('does not count a call that does not rotate the session', async () => {
    rotationAnswer = () => ({ status: 200 })
    const { poll } = await pollAcross(() => api.get('/me/password'))
    await expect(poll).rejects.toBeDefined()
    expect(assigned).toBe('/login')
  })

  it('does not count a passkey read or a delete of anything else as a rotation', async () => {
    rotationAnswer = () => ({ status: 200 })
    const { poll } = await pollAcross(() => api.get('/me/passkeys/0b6f1c2e-5d3a-4c7b-9e1f-2a8d4b6c7e90'))
    await expect(poll).rejects.toBeDefined()
    expect(assigned).toBe('/login')
  })

  // The server deletes the old session row before it answers the proof, so the
  // poll's 401 can arrive while the proof's own answer is still on its way.
  it('waits for a rotation that is still in flight, then retries once', async () => {
    let finishProof!: () => void
    const proofGate = new Promise<void>((r) => { finishProof = r })
    let pollGate!: () => void
    const gate = new Promise<void>((r) => { pollGate = r })
    let proofDone = false
    let polls = 0
    let retriedAfterProof: boolean | undefined
    serve(async (c) => {
      if (c.url === '/auth/local/passkey/start') { await proofGate; proofDone = true; return { status: 200, data: {} } }
      polls++
      if (polls === 1) { await gate; return unauthorized }
      retriedAfterProof = proofDone
      return { status: 200, data: { ok: true } }
    })
    const poll = api.get('/tickets')
    const proof = api.post('/auth/local/passkey/start', {})
    await tick()
    pollGate() // the 401 arrives first
    await tick()
    expect(polls).toBe(1) // not retried yet, and not signed out
    expect(assigned).toBeUndefined()
    finishProof()
    await proof
    await expect(poll).resolves.toMatchObject({ data: { ok: true } })
    expect(retriedAfterProof).toBe(true)
    expect(polls).toBe(2)
    expect(assigned).toBeUndefined()
  })

  it('signs out when the request is refused again after waiting for the rotation', async () => {
    let finishProof!: () => void
    const proofGate = new Promise<void>((r) => { finishProof = r })
    let pollGate!: () => void
    const gate = new Promise<void>((r) => { pollGate = r })
    let polls = 0
    serve(async (c) => {
      if (c.url === '/me/reauth') { await proofGate; return { status: 204 } }
      polls++
      if (polls === 1) await gate
      return unauthorized
    })
    const poll = api.get('/tickets')
    const proof = api.post('/me/reauth', { password: 'pw' })
    await tick()
    pollGate()
    await tick()
    finishProof()
    await proof
    await expect(poll).rejects.toBeDefined()
    expect(polls).toBe(2)
    expect(assigned).toBe('/login')
  })

  // A wrong password is the login page's own answer. The budget behind it is
  // charged once, so the request is never sent twice.
  it('does not send a sign-in request again after a proof', async () => {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    serve(async (c) => {
      if (c.url === '/me/reauth') return { status: 204 }
      await gate
      return unauthorized
    })
    const login = api.post('/auth/local/login', { email: 'a@example.com', password: 'wrong' })
    await tick()
    await api.post('/me/reauth', { password: 'pw' })
    release()
    await expect(login).rejects.toBeDefined()
    expect(calls.filter((c) => c.url === '/auth/local/login')).toHaveLength(1)
  })

  it('signs out for a plain 401 with no proof in between', async () => {
    serve(async () => unauthorized)
    const poll = api.get('/tickets')
    await expect(poll).rejects.toBeDefined()
    expect(calls).toHaveLength(1)
    expect(assigned).toBe('/login')
  })

  it('signs out when the second answer is 401 too', async () => {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    serve(async (c, n) => {
      if (c.url === '/me/reauth') return { status: 204 }
      if (n === 1) await gate
      return unauthorized
    })
    const poll = api.get('/tickets')
    await tick()
    await api.post('/me/reauth', { password: 'pw' })
    release()
    await expect(poll).rejects.toBeDefined()
    expect(calls.filter((c) => c.url === '/tickets')).toHaveLength(2)
    expect(assigned).toBe('/login')
  })

  it('signs out for a request sent after the proof', async () => {
    serve(async (c) => (c.url === '/me/reauth' ? { status: 204 } : unauthorized))
    await api.post('/me/reauth', { password: 'pw' })
    await expect(api.get('/tickets')).rejects.toBeDefined()
    expect(calls.filter((c) => c.url === '/tickets')).toHaveLength(1)
    expect(assigned).toBe('/login')
  })
})

describe('rotationCount', () => {
  it('rises once per settled rotating call, success or refusal, and not for other calls', async () => {
    serve((_c, n) => {
      if (n === 1) return { status: 200, data: {} }
      if (n === 2) return refused('mfa_required')
      return { status: 200, data: [] }
    })
    const before = rotationCount()

    await api.post('/me/passkeys/register/start')
    expect(rotationCount()).toBe(before + 1)

    await expect(api.post('/me/passkeys/register/start')).rejects.toBeTruthy()
    expect(rotationCount()).toBe(before + 2)

    await api.get('/me/passkeys')
    expect(rotationCount()).toBe(before + 2)
  })
})

// Keeps the helper types honest.
void AxiosHeaders
