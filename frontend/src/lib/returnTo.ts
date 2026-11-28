// Where to send a person back to after a round trip through the identity
// provider (H1/H2 step-up: "Sign in again with ...").
//
// MERGE NOTE: the H6 branch (OAuth authorization code and consent page) carries
// its own src/lib/returnTo.ts. This file is the minimal shared helper WP-S
// needs, written under the same path on purpose so that merging the two shows
// up as an add/add conflict instead of two helpers drifting apart. Keep H6's
// version when they meet, and keep these names (RETURN_TO_KEY, storeReturnTo,
// peekReturnTo, takeReturnTo) or change the callers: ReauthDialog, LoginPage
// and the dashboard route.

export const RETURN_TO_KEY = 'ghd:return-to'

/**
 * Only a path on this site is ever followed: it starts with one slash, so not a
 * scheme-relative `//host` or a `/\host` that a browser reads as one, and it is
 * not the sign-in page, which would make a loop of a person who is signed in.
 */
function isSitePath(value: string): boolean {
  if (!value.startsWith('/') || value.startsWith('//') || value.startsWith('/\\')) return false
  // No control characters: a newline in a header-bound value is not a path.
  for (const ch of value) {
    const code = ch.charCodeAt(0)
    if (code < 0x20 || code === 0x7f) return false
  }
  const path = value.split(/[?#]/, 1)[0]
  return path !== '/login' && !path.startsWith('/login/')
}

/** Remembers a path and query for this tab. Anything that is not a path on this site is not stored. */
export function storeReturnTo(path: string): void {
  if (!isSitePath(path)) return
  try {
    sessionStorage.setItem(RETURN_TO_KEY, path)
  } catch {
    // Storage blocked: the person lands on the dashboard instead.
  }
}

/** The remembered path, left in place. */
export function peekReturnTo(): string | null {
  try {
    const value = sessionStorage.getItem(RETURN_TO_KEY)
    return value !== null && isSitePath(value) ? value : null
  } catch {
    return null
  }
}

/** The remembered path, forgotten at the same time. */
export function takeReturnTo(): string | null {
  const value = peekReturnTo()
  try {
    sessionStorage.removeItem(RETURN_TO_KEY)
  } catch {
    // Nothing to clear.
  }
  return value
}
