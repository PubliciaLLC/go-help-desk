// Where a person was going when a sign-in interrupted them. Two flows write
// it and one place reads it:
//
//   - the OAuth consent page: it is reached from another app, with a
//     one-time handle in its address, and the address has to survive a trip
//     through /login: password, passkey, SAML, OIDC, the MFA step and a forced
//     password change all end at "read and clear this".
//   - the re-authentication dialog ("Confirm it's you", ReauthDialog): "Sign in again with <provider>"
//     leaves the SPA, and the dashboard route takes the person back.
//
// Per tab (sessionStorage), like every other piece of sign-in state. The newest
// place wins. A path is forgotten when the person signs out, and after
// RETURN_TO_TTL_MS: an address left behind by an abandoned round trip must not
// steer a later visit to the dashboard.
export const RETURN_TO_KEY = 'ghd:return-to'
export const RETURN_TO_AT_KEY = 'ghd:return-to:at'
export const RETURN_TO_TTL_MS = 15 * 60 * 1000

/**
 * Remember a path and its query (never the fragment) and the time. Anything
 * that is not a path on this site is not stored, and what was there stays.
 */
export function rememberReturnTo(path: string): void {
  const safe = safeReturnPath(path)
  if (safe === null) return
  try {
    sessionStorage.setItem(RETURN_TO_KEY, safe)
    sessionStorage.setItem(RETURN_TO_AT_KEY, String(Date.now()))
  } catch {
    // Storage blocked: the sign-in lands on the dashboard instead.
  }
}

export function forgetReturnTo(): void {
  try {
    sessionStorage.removeItem(RETURN_TO_KEY)
    sessionStorage.removeItem(RETURN_TO_AT_KEY)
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
 *
 * The sign-in page is refused too, in any case (the router matches
 * `/Login` as well): a person who is signed in and sent there goes round again.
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
  const lower = resolved.pathname.toLowerCase()
  if (lower === '/login' || lower.startsWith('/login/')) return null
  return path
}

// The kept path, or null when there is none, it is unsafe, or it is too old.
// A path with no time beside it is followed: it was written by code that does
// not keep one, and the validation above is what matters for those.
function read(): string | null {
  try {
    const value = sessionStorage.getItem(RETURN_TO_KEY)
    const at = sessionStorage.getItem(RETURN_TO_AT_KEY)
    if (at !== null) {
      const age = Date.now() - Number(at)
      if (!Number.isFinite(age) || age > RETURN_TO_TTL_MS) return null
    }
    return safeReturnPath(value)
  } catch {
    return null
  }
}

/** The remembered path, left in place. Null when there is none or it is unsafe or too old. */
export function peekReturnTo(): string | null {
  return read()
}

/** Read the remembered path and clear it, whatever it held. Null when there is none or it is unsafe. */
export function takeReturnTo(): string | null {
  const p = read()
  forgetReturnTo()
  return p
}
