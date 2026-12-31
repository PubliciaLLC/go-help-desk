import { useEffect, useState } from 'react'

const tokenIn = (part: string) => new URLSearchParams(part.slice(1)).get('token')

const without = (part: string) => {
  const params = new URLSearchParams(part.slice(1))
  if (!params.has('token')) return part
  params.delete('token')
  const rest = params.toString()
  return rest ? part[0] + rest : ''
}

// The token of a link opened from the mail. It is after the #, which a browser
// never sends to a server; a link mailed before 1.3.0 has it after the ?.
export function useUrlToken() {
  // Read once, into state: the effect below removes it from the address, and a
  // later render would otherwise find none.
  const [token] = useState(() => tokenIn(window.location.hash) ?? tokenIn(window.location.search) ?? '')

  // The link is a credential. Once read it does not stay in the address bar,
  // the browser's history or a Referer header.
  useEffect(() => {
    const { pathname, search, hash } = window.location
    const clean = pathname + without(search) + without(hash)
    if (clean !== pathname + search + hash) window.history.replaceState(window.history.state, '', clean)
  }, [])

  return token
}
