import { useCallback, useEffect, useRef, useState } from 'react'
import { requestConsent, approveConsent, denyConsent } from '@/api/connections'
import { logout } from '@/api/auth'
import { extractError, extractErrorCode, apiRefusal, isRefusedProof } from '@/api/client'
import type {
  ConnectionScope,
  ConnectRequestDetails,
  ConnectRequestError,
  Role,
} from '@/api/types'
import { useAuthStore } from '@/store/auth'
import { useSiteBranding } from '@/hooks/useSiteBranding'
import { forgetReturnTo, rememberReturnTo } from '@/lib/returnTo'
import { forgetCCLink } from '@/lib/ccLink'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'

// The consent page: an app has sent the person here to ask for a
// connection to this help desk. The address holds a one-time handle
// (/connect?request=<handle>); it is sent to the server in a body, never in a
// path, and never shown. What this page shows is what the server answers, and
// the text that an app or an address bar could influence is never rendered as
// text of ours: error codes are looked up, the app's name is quoted and labelled
// as unchecked, and the only link out is the one the server holds for an error.

// Why the browser was sent here without a request (/connect?error=<code>): the
// code is a key into this list and never text, as on the login page.
const PAGE_ERRORS = new Map<string, string>([
  ['unavailable', 'Connecting apps is turned off on this help desk, or cannot be used right now. Ask an administrator.'],
  ['rate_limited', 'Too many requests were made. Wait a minute, then start again from the app.'],
  ['unknown_app', 'This help desk does not know the app that sent you here. Start again from the app.'],
  ['bad_redirect', 'The address the app asked to return to is not one this help desk allows.'],
  ['invalid_request', 'The request from the app was not valid. Start again from the app.'],
])
const PAGE_ERROR_FALLBACK = 'The request from the app could not be started. Start again from the app.'

// What an app did wrong, when it was kept to be carried back (an error request).
const REQUEST_ERRORS = new Map<string, string>([
  ['invalid_request', 'The request from the app was not valid.'],
  ['unsupported_response_type', 'The app asked in a way this help desk does not support.'],
  ['invalid_scope', 'The app asked for access this help desk does not offer.'],
  ['invalid_target', 'The app asked to connect to something other than this help desk.'],
])
const REQUEST_ERROR_FALLBACK = 'The request from the app could not be completed.'

const UNAVAILABLE = PAGE_ERRORS.get('unavailable') as string

// The page's own requests (load, Cancel) are limited per network address. Not
// a refusal of the request: on Cancel the button stays, and a reload later
// shows the question again.
const RATE_LIMITED = 'Too many requests came from this network. Wait a minute, then reload this page.'

// What the server refuses a request, approve or deny with, by code.
const REFUSALS = new Map<string, string>([
  ['request_not_found', 'This request has expired, was replaced by a newer one, or was already used. Start again from the app.'],
  ['request_other_browser', 'Start the connection again from the app on this device.'],
  // Another request was started from this browser after this one: it is the
  // one that counts now, and this one cannot be answered.
  ['request_replaced', 'This request was replaced by a newer one in this browser. Start again from the app, and answer that one.'],
  // An administrator changed the list of places apps may return to while this
  // page was open (or the app's address never was on it).
  ['redirect_not_allowed', 'The address this app returns to is not one this help desk allows. Nothing was connected. Ask an administrator, or start again from the app.'],
  ['unavailable', UNAVAILABLE],
])

// The server answers a half signed-in person (a password accepted, a second
// factor or a new password still owed) with 403, not 401, so the API client has
// not sent them anywhere: this page does, as it does for a lost session.
const FINISH_SIGNING_IN = new Set(['mfa_required', 'password_change_required'])

const UNSHOWABLE =
  'This help desk cannot describe this request safely, so nothing was connected. Start again from the app.'

const READ_WORDS: Record<Role, string> = {
  user: 'See your tickets, their replies, and the list of files attached to them.',
  staff: 'See every ticket you can see, including internal notes.',
  admin: 'See every ticket you can see, including internal notes.',
}
const WRITE_WORDS: Record<Role, string> = {
  user: 'File tickets, reply, and open follow-ups, as you.',
  staff:
    'File tickets for anyone, reply to requesters (they are emailed), post internal notes, assign tickets and change their status, as you.',
  admin:
    'File tickets for anyone, reply to requesters (they are emailed), post internal notes, assign tickets and change their status, including closing tickets, as you.',
}

const READ: ConnectionScope = 'tickets:read'
const WRITE: ConnectionScope = 'tickets:write'

type View =
  | { kind: 'loading' }
  | { kind: 'no-request' }
  | { kind: 'page-error'; code: string }
  | { kind: 'signin' }
  | { kind: 'error-request'; data: ConnectRequestError }
  | { kind: 'pending'; data: ConnectRequestDetails }
  | { kind: 'refused'; message: string }

type Done = 'allowed' | 'cancelled'

function isDetails(a: ConnectRequestError | ConnectRequestDetails): a is ConnectRequestDetails {
  return 'client_name' in a
}

const LOOPBACK_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]'])

/**
 * An address the browser may be sent to: https, or http on this computer.
 * Anything else (another scheme, http to a host out on the network, an address
 * that does not parse) is null. The help desk only ever registers those two.
 */
function webUrl(raw: string): URL | null {
  try {
    const u = new URL(raw)
    if (u.protocol === 'https:') return u
    if (u.protocol === 'http:' && LOOPBACK_HOSTS.has(u.hostname)) return u
    return null
  } catch {
    return null
  }
}

/** The host with its registrable domain in bold, so `claude.ai.evil.com` reads as `evil.com`. */
function Host({ host, domain }: { host: string; domain: string }) {
  // The domain comes from the server (it needs the public-suffix list), but it
  // is only believed where it is a whole-label suffix of the host that is shown:
  // `notclaude.ai` does not end in the domain `claude.ai`.
  const d = domain.toLowerCase()
  if (d !== '' && (host === d || host.endsWith('.' + d))) {
    return (
      <span className="wrap-anywhere">
        {host.slice(0, host.length - d.length)}
        <strong className="font-bold text-fg">{d}</strong>
      </span>
    )
  }
  return <strong className="wrap-anywhere font-bold text-fg">{host}</strong>
}

const HOLD_MS = 500

/**
 * True once the page has been in view, in a focused window, for HOLD_MS. A
 * double-click attack closes a popup on the first click so that the second
 * lands on whatever has just appeared underneath; a button that stays off
 * until the page has been looked at for a moment is not there to be hit.
 * Leaving the tab or the window switches it off again.
 */
function useAttended(): boolean {
  const [ready, setReady] = useState(false)
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const stop = () => {
      clearTimeout(timer)
      setReady(false)
    }
    const start = () => {
      stop()
      if (document.visibilityState === 'visible' && document.hasFocus()) {
        timer = setTimeout(() => setReady(true), HOLD_MS)
      }
    }
    start()
    document.addEventListener('visibilitychange', start)
    window.addEventListener('focus', start)
    window.addEventListener('blur', stop)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', start)
      window.removeEventListener('focus', start)
      window.removeEventListener('blur', stop)
    }
  }, [])
  return ready
}

export function ConnectPage() {
  const { name: siteName } = useSiteBranding()
  const clearUser = useAuthStore((s) => s.clear)
  const [handle] = useState(() => new URLSearchParams(window.location.search).get('request') ?? '')
  const [pageError] = useState(() => new URLSearchParams(window.location.search).get('error'))
  const [view, setView] = useState<View>(() =>
    pageError !== null ? { kind: 'page-error', code: pageError } : handle === '' ? { kind: 'no-request' } : { kind: 'loading' },
  )
  const [write, setWrite] = useState(false)
  const [disconnectOlder, setDisconnectOlder] = useState(false)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<Done | null>(null)
  const [problem, setProblem] = useState<React.ReactNode>(null)
  const headingRef = useRef<HTMLHeadingElement>(null)
  // Counts the questions put to the person; a new one is a new page, so its
  // Allow waits again (see useAttended) even if React kept the old one mounted.
  const [asked, setAsked] = useState(0)
  // One answer at a time, even for two clicks in one tick.
  const inflight = useRef(false)

  // A 401 has already sent the browser to /login: the API client's interceptor
  // does that for every call, after keeping the address (lib/returnTo.ts). The
  // page only says so, and makes sure the address is kept. Navigating here too
  // would start a second navigation on top of the first.
  const waitForSignIn = useCallback(() => {
    rememberReturnTo(window.location.pathname + window.location.search)
    setView({ kind: 'signin' })
  }, [])

  // Sign in on purpose (a stale session, or "Not you?"): nothing sent the
  // browser, so this does, with the address kept for the way back.
  const goToSignIn = useCallback(() => {
    waitForSignIn()
    window.location.assign('/login')
  }, [waitForSignIn])

  const load = useCallback(
    async (isCurrent: () => boolean) => {
      // Before the first call, so a 401 (which sends the person to /login at
      // once) finds the address, handle included, already kept.
      rememberReturnTo(window.location.pathname + window.location.search)
      try {
        const answer = await requestConsent(handle)
        if (!isCurrent()) return
        // The server answered without sending anyone to sign in: nothing to return to.
        forgetReturnTo()
        if (isDetails(answer)) {
          // A role or an address this page cannot put in words is not asked
          // about: a question it cannot show is not one to answer.
          if (!(answer.you.role in READ_WORDS) || webUrl(answer.redirect.uri) === null) {
            setView({ kind: 'refused', message: UNSHOWABLE })
            return
          }
          // The default is the role's rule, not the server's say-so: requesters
          // get what the app asked for; staff and administrators get read only.
          setWrite(answer.you.role === 'user' && answer.scopes_requested.includes(WRITE))
          setAsked((n) => n + 1)
          setView({ kind: 'pending', data: answer })
        } else {
          setView({ kind: 'error-request', data: answer })
        }
      } catch (err) {
        if (!isCurrent()) return
        // A 401 sends the person to sign in (the interceptor), except one that
        // answers a proof on a session that is still good: that is said here.
        if (apiRefusal(err).status === 401 && !isRefusedProof(err)) {
          waitForSignIn()
          return
        }
        if (FINISH_SIGNING_IN.has(extractErrorCode(err))) {
          goToSignIn()
          return
        }
        forgetReturnTo()
        const code = extractErrorCode(err)
        if (code === 'rate_limited') {
          setView({ kind: 'refused', message: RATE_LIMITED })
          return
        }
        setView({ kind: 'refused', message: REFUSALS.get(code) ?? extractError(err) })
      }
    },
    [handle, waitForSignIn, goToSignIn],
  )

  useEffect(() => {
    if (view.kind !== 'loading') return
    let current = true
    void load(() => current)
    return () => {
      current = false
    }
    // Runs once for the handle in the address; `view` changing must not start it again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [load])

  // Only the address the person was shown is followed: the origin of the
  // request's own redirect, with the code or the error on it.
  function follow(redirectTo: string, outcome: Done, shown: string) {
    const target = webUrl(redirectTo)
    const expected = webUrl(shown)
    if (target === null || expected === null || target.origin !== expected.origin) {
      setProblem('The help desk gave an address the browser will not open. Start again from the app.')
      return
    }
    setDone(outcome)
    headingRef.current?.focus()
    window.location.assign(target.href)
  }

  async function allow(d: ConnectRequestDetails) {
    if (inflight.current) return
    inflight.current = true
    setProblem(null)
    setBusy(true)
    try {
      // Write only if it was offered and ticked: what is sent is what was shown.
      const scopes: ConnectionScope[] = write && d.scopes_requested.includes(WRITE) ? [READ, WRITE] : [READ]
      const { redirect_to } = await approveConsent({
        handle,
        scopes,
        role: d.you.role,
        disconnect_older: disconnectOlder && d.existing_connections > 0,
      })
      follow(redirect_to, 'allowed', d.redirect.uri)
    } catch (err) {
      const code = extractErrorCode(err)
      if (apiRefusal(err).status === 401) {
        waitForSignIn()
      } else if (FINISH_SIGNING_IN.has(code)) {
        goToSignIn()
      } else if (code === 'reauth_required') {
        // The API client has already asked: its dialog (H1/H2) proves who the
        // person is and sends this same call again. What reaches here is the
        // refusal after that, because the person closed the dialog or the proof
        // did not stick. Nothing was connected, and Allow asks again.
        setProblem('Confirm it is you before connecting an app. Choose Allow to try again.')
      } else if (code === 'role_changed') {
        setProblem('Your access changed while this page was open. Review it again.')
        setView({ kind: 'loading' })
        await load(() => true)
        // The question under the focused button is gone; start at the top.
        headingRef.current?.focus()
      } else if (code === 'too_many_connections') {
        setProblem(
          <>
            You already have as many connected apps as are allowed. Disconnect an app on your{' '}
            <a href="/account" target="_blank" rel="noopener noreferrer" className="text-link underline">Account page</a> first.
          </>,
        )
      } else if (REFUSALS.has(code)) {
        setView({ kind: 'refused', message: REFUSALS.get(code) as string })
      } else {
        setProblem(extractError(err))
      }
    } finally {
      inflight.current = false
      setBusy(false)
    }
  }

  async function cancel(d: ConnectRequestDetails) {
    if (inflight.current) return
    inflight.current = true
    setProblem(null)
    setBusy(true)
    try {
      const { redirect_to } = await denyConsent(handle)
      follow(redirect_to, 'cancelled', d.redirect.uri)
    } catch (err) {
      const code = extractErrorCode(err)
      if (REFUSALS.has(code)) setView({ kind: 'refused', message: REFUSALS.get(code) as string })
      else if (code === 'rate_limited') setProblem(RATE_LIMITED)
      else setProblem(extractError(err))
    } finally {
      inflight.current = false
      setBusy(false)
    }
  }

  async function signOut() {
    setProblem(null)
    try {
      await logout()
    } catch {
      setProblem('Sign-out could not be confirmed, so you may still be signed in here. Try again.')
      return
    }
    forgetCCLink()
    clearUser()
    goToSignIn()
  }

  return (
    <main className="flex min-h-screen items-start justify-center bg-canvas px-3 py-16">
      <Card className="w-full max-w-md">
        <CardHeader>
          <h1
            ref={headingRef}
            tabIndex={-1}
            className="text-xl font-semibold leading-tight tracking-tight outline-none wrap-anywhere"
          >
            Connect an app to {siteName}
          </h1>
        </CardHeader>
        <CardContent className="space-y-4 text-sm text-fg-soft">
          {view.kind === 'loading' && <p role="status">Checking the request…</p>}
          {view.kind === 'signin' && <p role="status">Taking you to sign in…</p>}

          {view.kind === 'no-request' && (
            <p>
              This page is opened by an app that wants to connect. Start from the app, and it will
              bring you here.
            </p>
          )}

          {view.kind === 'page-error' && (
            <p role="alert">{PAGE_ERRORS.get(view.code) ?? PAGE_ERROR_FALLBACK} Nothing was connected.</p>
          )}

          {view.kind === 'refused' && <p role="alert">{view.message}</p>}

          {view.kind === 'error-request' && <ErrorRequest data={view.data} />}

          {view.kind === 'pending' && (
            <Pending
              key={asked}
              d={view.data}
              siteName={siteName}
              write={write}
              onWrite={setWrite}
              disconnectOlder={disconnectOlder}
              onDisconnectOlder={setDisconnectOlder}
              busy={busy}
              done={done}
              problem={problem}
              onAllow={() => void allow(view.data)}
              onCancel={() => void cancel(view.data)}
              onSignOut={() => void signOut()}
            />
          )}
        </CardContent>
      </Card>
    </main>
  )
}

function ErrorRequest({ data }: { data: ConnectRequestError }) {
  // The name and the link are one URL: what is said is where it goes.
  const link = webUrl(data.return_to)
  return (
    <>
      <p role="alert">
        {REQUEST_ERRORS.get(data.error) ?? REQUEST_ERROR_FALLBACK} Nothing was connected.
      </p>
      {link !== null ? (
        <p>
          <a href={link.href} rel="noreferrer noopener" className="font-medium text-link underline wrap-anywhere">
            Return to {link.hostname}
          </a>
        </p>
      ) : (
        <p>You can close this tab.</p>
      )}
    </>
  )
}

interface PendingProps {
  d: ConnectRequestDetails
  siteName: string
  write: boolean
  onWrite: (v: boolean) => void
  disconnectOlder: boolean
  onDisconnectOlder: (v: boolean) => void
  busy: boolean
  done: Done | null
  problem: React.ReactNode
  onAllow: () => void
  onCancel: () => void
  onSignOut: () => void
}

function Pending(p: PendingProps) {
  const { d } = p
  const role = d.you.role
  const writeOffered = d.scopes_requested.includes(WRITE)
  // The address that will be followed (load() has already refused one that
  // does not parse). Its host is what is shown; the server's strings are only
  // consulted where they could make the page say more than the address does.
  const target = webUrl(d.redirect.uri) as URL
  const host = target.hostname
  const onThisComputer = LOOPBACK_HOSTS.has(host)
  const warnLoopback = onThisComputer || d.redirect.kind === 'loopback'
  const hostDisagrees = d.redirect.host.toLowerCase() !== host
  const attended = useAttended()
  const locked = p.busy || p.done !== null
  const name = d.client_name.trim()

  return (
    <>
      <div>
        {name !== '' ? (
          <>
            <p className="font-semibold text-fg wrap-anywhere">
              &ldquo;<bdi>{name}</bdi>&rdquo;
            </p>
            <p className="text-xs text-fg-muted">
              The name the app gave itself; {p.siteName} has not checked it.
            </p>
          </>
        ) : (
          <p className="font-semibold text-fg">An app that did not give a name</p>
        )}
        {d.first_seen && <p className="mt-1 text-fg-muted">First time on this help desk.</p>}
      </div>

      <div className="space-y-2">
        {onThisComputer ? (
          <p>
            After you allow it, you go back to <strong className="font-bold text-fg">an app on this computer</strong>.
          </p>
        ) : (
          <p>
            After you allow it, you go back to <Host host={host} domain={d.redirect.registrable_domain} />.
          </p>
        )}
        {warnLoopback && (
            <p
              role="note"
              className="rounded border border-warning-border bg-warning-soft px-3 py-2 text-warning-fg-strong"
            >
              Only continue if you started this from an app on this computer just now. A website
              cannot use this connection, but any program on this computer can claim to be this app.
            </p>
        )}
        <details open={hostDisagrees}>
          <summary className="cursor-pointer text-fg-muted">Details</summary>
          <p className="mt-1 text-xs text-fg-muted wrap-anywhere"><bdi>{d.redirect.uri}</bdi></p>
        </details>
      </div>

      <fieldset className="space-y-2" disabled={locked}>
        <legend className="mb-1 font-medium text-fg">What it may do</legend>
        {writeOffered ? (
          <>
            <label className="flex cursor-pointer items-start gap-2">
              <input
                type="radio"
                name="access"
                className="mt-0.5 h-4 w-4 shrink-0 border-border-strong text-primary focus:ring-ring"
                checked={!p.write}
                onChange={() => p.onWrite(false)}
              />
              <span>
                <span className="font-medium text-fg">Read only</span>
                <span className="block">{READ_WORDS[role]}</span>
              </span>
            </label>
            <label className="flex cursor-pointer items-start gap-2">
              <input
                type="radio"
                name="access"
                className="mt-0.5 h-4 w-4 shrink-0 border-border-strong text-primary focus:ring-ring"
                checked={p.write}
                onChange={() => p.onWrite(true)}
              />
              <span>
                <span className="font-medium text-fg">Read and write</span>
                <span className="block">
                  {READ_WORDS[role]} {WRITE_WORDS[role]}
                </span>
              </span>
            </label>
          </>
        ) : (
          <p>
            <span className="font-medium text-fg">Read only. </span>
            {READ_WORDS[role]}
          </p>
        )}
        {role === 'admin' && <p>It cannot change settings, users, groups or keys.</p>}
      </fieldset>

      <p>It acts as you, with exactly your access, and everything it does is recorded as you, through this app.</p>

      {role !== 'user' && (
        <p
          role="note"
          className="rounded border border-warning-border bg-warning-soft px-3 py-2 text-warning-fg-strong"
        >
          Text in tickets, including from people outside your organisation, can try to instruct the
          assistant; anything it replies is emailed.
        </p>
      )}

      {d.existing_connections > 0 && (
        <div className="space-y-2">
          <p>
            You already have {d.existing_connections}{' '}
            {d.existing_connections === 1 ? 'connection' : 'connections'} to this app.
          </p>
          <label className="flex cursor-pointer items-start gap-2">
            <input
              type="checkbox"
              className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
              checked={p.disconnectOlder}
              disabled={locked}
              onChange={(e) => p.onDisconnectOlder(e.target.checked)}
            />
            <span>Also disconnect my older connections to this app</span>
          </label>
        </div>
      )}

      <p className="text-fg-muted wrap-anywhere">
        Signed in as <bdi>{d.you.display_name}</bdi> (<bdi>{d.you.email}</bdi>). Not you?{' '}
        <button type="button" className="text-link underline" disabled={locked} onClick={p.onSignOut}>
          Sign out
        </button>
      </p>

      {p.problem !== null && (
        <p role="alert" className="text-danger-fg">
          {p.problem}
        </p>
      )}

      {p.done !== null && (
        <p role="status" className="font-medium text-fg">
          {p.done === 'allowed' ? 'Allowed. ' : 'Cancelled. '}You can close this tab.
        </p>
      )}

      {!attended && !locked && (
        <p id="allow-hint" className="text-xs text-fg-muted">
          Allow turns on in a moment, once this page has been in view.
        </p>
      )}
      <div className="flex gap-2">
        <Button
          type="button"
          className="flex-1"
          disabled={locked || !attended}
          aria-describedby={!attended && !locked ? 'allow-hint' : undefined}
          onClick={p.onAllow}
        >
          Allow
        </Button>
        <Button type="button" variant="outline" className="flex-1" disabled={locked} onClick={p.onCancel}>
          Cancel
        </Button>
      </div>
    </>
  )
}
