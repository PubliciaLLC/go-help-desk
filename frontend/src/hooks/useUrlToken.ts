import { useEffect, useState } from 'react'

// The token of a link opened from the mail.
export function useUrlToken() {
  // Read once, into state: the effect below removes it from the address, and a
  // later render would otherwise find none.
  const [token] = useState(() => new URLSearchParams(window.location.search).get('token') ?? '')

  // The link is a credential. Once read it does not stay in the address bar,
  // the browser's history or a Referer header.
  useEffect(() => {
    const { pathname, search, hash } = window.location
    const params = new URLSearchParams(search)
    if (!params.has('token')) return
    params.delete('token')
    const rest = params.toString()
    window.history.replaceState(window.history.state, '', pathname + (rest ? `?${rest}` : '') + hash)
  }, [])

  return token
}
