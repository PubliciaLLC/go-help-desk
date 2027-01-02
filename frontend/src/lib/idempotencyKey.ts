import { useRef } from 'react'
import { extractError, extractErrorCode } from '@/api/client'

// The Idempotency-Key the server reads on POST /tickets and
// POST /tickets/{id}/replies (docs/DESIGN.md, Idempotency-Key). A retry with the
// same key and the same request returns what the first one made, so a double
// click or a commit whose outcome was unknown cannot file a ticket twice.

/**
 * A fresh random key: a UUID, which is 36 visible ASCII characters, inside the
 * server's 1 to 128.
 *
 * crypto.randomUUID exists only in a secure context (https or localhost), and a
 * help desk can be served over plain http on an intranet name, so the fallback
 * builds a version 4 UUID from getRandomValues, which works everywhere.
 */
export function newIdempotencyKey(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 0x0f) | 0x40
  b[8] = (b[8] & 0x3f) | 0x80
  const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
}

/**
 * The key of the request a form is about to send.
 *
 * The key follows the request, not the form: the same request again (a
 * resubmit after a failure, a double click) gets the key it had, and a request
 * whose content changed gets a new one, so the page never sends one key with two
 * different bodies (the server would refuse that with 422). After a success the
 * caller renews, so the same words sent later are a new ticket or reply.
 */
export function useIdempotencyKey() {
  const memo = useRef<{ key: string; request: string } | null>(null)
  return {
    keyFor(request: unknown): string {
      const fingerprint = JSON.stringify(request)
      if (memo.current?.request !== fingerprint) {
        memo.current = { key: newIdempotencyKey(), request: fingerprint }
      }
      return memo.current.key
    },
    renew() {
      memo.current = null
    },
  }
}

/**
 * The words for a failed save. `outcome_unknown` means the server could not say
 * whether the change was kept; the retry carries the same key, so it either
 * returns what was saved or saves it once, and the person is told so. Every other
 * answer is the server's own message.
 */
export function saveError(err: unknown): string {
  if (extractErrorCode(err) === 'outcome_unknown') {
    return 'We could not confirm this was saved. Try again: it will not be sent twice.'
  }
  return extractError(err)
}
