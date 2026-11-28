// Where a person was going when a sign-in interrupted them (H6). The consent
// page is reached from another app, with a one-time handle in its address, and
// the address has to survive a trip through /login: password, passkey, SAML,
// OIDC, the MFA step and a forced password change all end at "read and clear
// this". Per tab (sessionStorage), like every other piece of sign-in state.
export const RETURN_TO_KEY = 'ghd:return-to'

/**
 * Remember a path and its query (never the fragment). Overwrites: the newest
 * place the person was trying to reach is the one to go back to.
 */
export function rememberReturnTo(path: string): void {
  try {
    sessionStorage.setItem(RETURN_TO_KEY, path)
  } catch {
    // Storage blocked: the sign-in lands on the dashboard instead.
  }
}

export function forgetReturnTo(): void {
  try {
    sessionStorage.removeItem(RETURN_TO_KEY)
  } catch {
    // Nothing to forget.
  }
}

// A percent-encoded control character (%00-%1f, %7f): nothing here ever asks for
// one, and `/%09` is the shape a filter that decodes later would let through.
const ENCODED_CONTROL = /%(?:[01][0-9a-f]|7f)/i

// A raw ASCII control character, tab and newline among them, or DEL.
function hasControl(p: string): boolean {
  for (let i = 0; i < p.length; i++) {
    const c = p.charCodeAt(i)
    if (c < 0x20 || c === 0x7f) return true
  }
  return ENCODED_CONTROL.test(p)
}

/**
 * `p` as a path to navigate to, or null. Accepted only when it is a path on
 * this origin: resolved against `origin` it must keep that origin (which refuses
 * `//evil.example`, and `/\evil.example`, which a browser reads the same way),
 * it must start with a single `/`, and it holds no control or tab character
 * (a browser drops a tab or newline inside a URL, so `/\t/evil.example`
 * becomes `//evil.example`). The result is the RESOLVED path and query, and
 * it never starts with `//` (`/.//evil.example` is refused).
 */
export function safeReturnPath(p: unknown, origin: string = window.location.origin): string | null {
  if (typeof p !== 'string' || p === '') return null
  if (!p.startsWith('/') || hasControl(p)) return null
  let resolved: URL
  try {
    resolved = new URL(p, origin)
  } catch {
    return null
  }
  if (resolved.origin !== origin) return null
  // What was checked is what is returned: `/.//evil` resolves to `//evil`, and a
  // page whose own pathname starts with two slashes is one careless
  // `location.href = location.pathname` from an open redirect.
  const path = resolved.pathname + resolved.search
  if (path.startsWith('//')) return null
  return path
}

/** Read the remembered path and clear it, whatever it held. Null when there is none or it is unsafe. */
export function takeReturnTo(): string | null {
  let p: string | null = null
  try {
    p = sessionStorage.getItem(RETURN_TO_KEY)
  } catch {
    return null
  }
  forgetReturnTo()
  return safeReturnPath(p)
}
