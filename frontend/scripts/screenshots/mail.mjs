// Reading the mail fake-smtp.mjs saved, for the seed. The server keeps only the
// SHA-256 of a link's token, so the live token exists in one place: the mail.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

// A saved message as text: the body is quoted-printable (soft line breaks and
// `=3D` for `=`), so both are undone before anything is matched.
export function mailText(raw) {
  return raw
    .replace(/=\r?\n/g, '')
    .replace(/=([0-9A-Fa-f]{2})/g, (_m, hex) => String.fromCharCode(parseInt(hex, 16)))
}

// True when a To: header of the message names `to`. A plain string match, so
// nothing in the address needs escaping.
export function addressedTo(text, to) {
  return text.split(/\r?\n/).some((l) => /^to:/i.test(l) && l.toLowerCase().includes(to.toLowerCase()))
}

// The token in an email-verification link, or null. The link is
// `<base>/verify-email#token=<64 hex>` (the token rides in the fragment so a
// server log never sees it, 56949807); links mailed before that used `?token=`,
// which is still read. Anything else after the `=` is not a token.
export function verifyTokenFrom(text) {
  const m = /\/verify-email[?#]token=([0-9a-f]{64})\b/.exec(text)
  return m ? m[1] : null
}

// The newest verification mail to `to` in `mailDir`, waiting for it: the outbox
// worker sends it after the signup call has answered, and sends a new one (with
// a new token) when a send is retried, so the newest is the live one.
export async function waitForVerifyToken(mailDir, to, timeoutMs = 30_000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const names = existsSync(mailDir) ? readdirSync(mailDir).filter((n) => n.endsWith('.eml')) : []
    names.sort((a, b) => parseInt(b, 10) - parseInt(a, 10))
    for (const name of names) {
      const text = mailText(readFileSync(join(mailDir, name), 'latin1'))
      if (!addressedTo(text, to)) continue
      const token = verifyTokenFrom(text)
      if (token) return token
    }
    await new Promise((r) => setTimeout(r, 500))
  }
  throw new Error(`no verification mail to ${to} in ${mailDir} within ${timeoutMs / 1000} s`)
}
