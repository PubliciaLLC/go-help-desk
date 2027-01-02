// The one pending "Confirm it's you" (H1/H2 step-up).
//
// The API client asks here when the server answers 403 `reauth_required`; the
// dialog mounted at the app root answers. Every request refused while one is
// pending waits on the same promise, so two refusals at once make one dialog.
// A plain module rather than React state because the asker is an axios
// interceptor, which has no component to hold it.

let pending: Promise<boolean> | null = null
// The server wants a proof it checks itself: signing in again through an identity
// provider would be refused.
let local = false
let finish: ((proved: boolean) => void) | null = null
const listeners = new Set<() => void>()

function notify() {
  for (const l of [...listeners]) l()
}

export const reauth = {
  /** Resolves true when the person proved who they are, false when they gave up. */
  request(opts: { local?: boolean } = {}): Promise<boolean> {
    if (opts.local) local = true
    if (!pending) {
      pending = new Promise<boolean>((resolve) => { finish = resolve })
      notify()
    }
    return pending
  },

  /** Answers every waiting request at once. A call with nothing pending does nothing. */
  settle(proved: boolean) {
    if (!finish) return
    const resolve = finish
    pending = null
    finish = null
    local = false
    resolve(proved)
    notify()
  },

  isOpen(): boolean {
    return pending !== null
  },

  /** Whether an identity provider's word is not enough this time. */
  isLocal(): boolean {
    return local
  },

  subscribe(listener: () => void): () => void {
    listeners.add(listener)
    return () => { listeners.delete(listener) }
  },
}
