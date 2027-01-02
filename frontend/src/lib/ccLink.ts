// The token of a copy's link that the person was sent away from to sign in
// (WP-24). A link that no longer opens the ticket for a guest may still be a
// copy's old link, which POST /me/cc-link trades for the ticket once the
// person is signed in. The sign-in round trip leaves the address bar, so the
// token is kept here: per tab (sessionStorage), read and forgotten by the
// guest page, forgotten on sign-out, and never sent anywhere but /me/cc-link.
export const CC_LINK_KEY = 'ghd:cc-link'

export function keepCCLink(token: string): void {
  try {
    sessionStorage.setItem(CC_LINK_KEY, token)
  } catch {
    // Storage blocked: the sign-in lands without the ticket, as before.
  }
}

/** The kept token, or null when there is none. Left in place. */
export function peekCCLink(): string | null {
  try {
    return sessionStorage.getItem(CC_LINK_KEY)
  } catch {
    return null
  }
}

export function forgetCCLink(): void {
  try {
    sessionStorage.removeItem(CC_LINK_KEY)
  } catch {
    // Nothing to forget.
  }
}
