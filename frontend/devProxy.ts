import type { ProxyOptions } from 'vite'

// A dev-server proxy entry that forwards to target and says the request came
// from there.
//
// The server refuses a browser request whose Origin is not the origin of
// BASE_URL (DESIGN: API hardening -> One request policy). `npm run dev` serves
// the page on :5173 and forwards /api and /mcp, so a POST would arrive with
// Origin http://localhost:5173 and sign-in would be refused. The proxy is the
// browser's stand-in for the server's own address, so it writes that address
// where the browser wrote its own; a request with no Origin keeps none.
export function devProxy(target: string): ProxyOptions {
  const origin = new URL(target).origin
  return {
    target,
    configure: (proxy) => {
      proxy.on('proxyReq', (req) => {
        if (req.getHeader('origin')) req.setHeader('origin', origin)
      })
    },
  }
}
