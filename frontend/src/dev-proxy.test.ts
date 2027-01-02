import { describe, expect, it } from 'vitest'
import { devProxy } from '../devProxy'

// The server refuses a browser request whose Origin is not BASE_URL's (DESIGN:
// API hardening -> One request policy). `npm run dev` serves the page on
// :5173 and proxies /api and /mcp to the server, so a POST would arrive with
// Origin http://localhost:5173 and sign-in would be refused. The proxy says
// the request came from the target's own origin.

type Handler = (req: { getHeader(n: string): unknown; setHeader(n: string, v: string): void }) => void

function proxied(target: string, headers: Record<string, string>) {
  const entry = devProxy(target)
  const handlers: Record<string, Handler> = {}
  entry.configure!(
    { on: (event: string, h: Handler) => (handlers[event] = h) } as never,
    entry as never,
  )
  const sent = { ...headers }
  handlers.proxyReq({
    getHeader: (n) => sent[n.toLowerCase()],
    setHeader: (n, v) => {
      sent[n.toLowerCase()] = v
    },
  })
  return sent
}

describe('dev proxy', () => {
  it('forwards to the target', () => {
    expect(devProxy('http://localhost:8080').target).toBe('http://localhost:8080')
  })

  it('rewrites the Origin a browser sent to the target origin', () => {
    const sent = proxied('http://localhost:8080', { origin: 'http://localhost:5173' })
    expect(sent.origin).toBe('http://localhost:8080')
  })

  it('does not invent an Origin where the request had none', () => {
    const sent = proxied('http://localhost:8080', { accept: 'application/json' })
    expect(sent.origin).toBeUndefined()
  })

  it('uses the origin of the target, not its path', () => {
    const sent = proxied('http://localhost:9000/ignored', { origin: 'http://localhost:5173' })
    expect(sent.origin).toBe('http://localhost:9000')
  })
})
