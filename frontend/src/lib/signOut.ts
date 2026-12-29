// "May": after a server error the cookie is already expired but the session row
// may remain. A second try tells nothing apart and succeeds either way.
export const SIGN_OUT_UNCONFIRMED =
  'Sign-out could not be confirmed, so you may still be signed in here. Try again.'
