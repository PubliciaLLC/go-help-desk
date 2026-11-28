import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { AxiosError, AxiosHeaders, type InternalAxiosRequestConfig } from 'axios'
import { api } from './client'
import { reauth } from '@/lib/reauth'

// H1/H2 step-up. A 403 `reauth_required` opens the dialog once and, when the
// person proves who they are, sends the refused request again, once. Every proof
// rotates the session id, so a request that was already in flight with the old
// cookie answers 401 and is not a sign-out.

type Answer = { status: number; data?: unknown }
type Handler = (config: InternalAxiosRequestConfig, call: number) => Answer | Promise<Answer>

let calls: InternalAxiosRequestConfig[]
let assigned: string | undefined
const original = window.location
const originalAdapter = api.defaults.adapter

function serve(handler: Handler) {
  api.defaults.adapter = async (config) => {
    calls.push(config)
    const answer = await handler(config, calls.length)
    const response = { data: answer.data ?? {}, status: answer.status, statusText: '', headers: {}, config }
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

  it.each(['/auth/local/mfa/verify', '/auth/local/passkey/finish'])('counts %s as a proof too', async (path) => {
    let release!: () => void
    const gate = new Promise<void>((r) => { release = r })
    serve(async (c, n) => {
      if (c.url === path) return { status: 204 }
      if (n === 1) { await gate; return unauthorized }
      return { status: 200 }
    })
    const poll = api.get('/tickets')
    await tick()
    await api.post(path, {})
    release()
    await poll
    expect(assigned).toBeUndefined()
  })

  it('signs out when the retry is refused as well', async () => {
    serve(async (c) => (c.url === '/me/reauth' ? { status: 204 } : unauthorized))
    const poll = api.get('/tickets')
    await expect(poll).rejects.toBeDefined() // no proof in between: an ordinary 401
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

// Keeps the helper types honest.
void AxiosHeaders
