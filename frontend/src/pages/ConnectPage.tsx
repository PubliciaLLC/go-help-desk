import { useCallback, useEffect, useState } from 'react'
import { requestConsent, approveConsent, denyConsent } from '@/api/connections'
import { logout } from '@/api/auth'
import { extractError, extractErrorCode, apiRefusal } from '@/api/client'
import type {
  ConnectionScope,
  ConnectRequestDetails,
  ConnectRequestError,
  Role,
} from '@/api/types'
import { useAuthStore } from '@/store/auth'
import { useSiteBranding } from '@/hooks/useSiteBranding'
import { forgetReturnTo, rememberReturnTo } from '@/lib/returnTo'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'

// The consent page (H6): an app has sent the person here to ask for a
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

// What the server refuses a request, approve or deny with, by code.
const REFUSALS = new Map<string, string>([
  ['request_not_found', 'This request has expired, was replaced by a newer one, or was already used. Start again from the app.'],
  ['request_other_browser', 'Start the connection again from the app on this device.'],
  ['unavailable', UNAVAILABLE],
])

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

/** An address the browser may be sent to: http or https, nothing else. */
function webUrl(raw: string): string | null {
  try {
    const u = new URL(raw)
    return u.protocol === 'https:' || u.protocol === 'http:' ? u.href : null
  } catch {
    return null
  }
}

/** The host with its registrable domain in bold, so `claude.ai.evil.com` reads as `evil.com`. */
function Host({ host, domain }: { host: string; domain: string }) {
  if (domain !== '' && (host === domain || host.endsWith('.' + domain))) {
    return (
      <span className="wrap-anywhere">
        {host.slice(0, host.length - domain.length)}
        <strong className="font-bold text-fg">{domain}</strong>
      </span>
    )
  }
  return <strong className="wrap-anywhere font-bold text-fg">{host}</strong>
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
          setWrite(answer.default_scopes.includes(WRITE))
          setView({ kind: 'pending', data: answer })
        } else {
          setView({ kind: 'error-request', data: answer })
        }
      } catch (err) {
        if (!isCurrent()) return
        if (apiRefusal(err).status === 401) {
          waitForSignIn()
          return
        }
        forgetReturnTo()
        const code = extractErrorCode(err)
        setView({ kind: 'refused', message: REFUSALS.get(code) ?? extractError(err) })
      }
    },
    [handle, waitForSignIn],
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

  function follow(redirectTo: string, outcome: Done) {
    const target = webUrl(redirectTo)
    if (target === null) {
      setProblem('The help desk gave an address the browser will not open. Start again from the app.')
      return
    }
    setDone(outcome)
    window.location.assign(target)
  }

  async function allow(d: ConnectRequestDetails) {
    setProblem(null)
    setBusy(true)
    try {
      const scopes: ConnectionScope[] = write ? [READ, WRITE] : [READ]
      const { redirect_to } = await approveConsent({
        handle,
        scopes,
        role: d.you.role,
        disconnect_older: disconnectOlder && d.existing_connections > 0,
      })
      follow(redirect_to, 'allowed')
    } catch (err) {
      const code = extractErrorCode(err)
      if (apiRefusal(err).status === 401) {
        waitForSignIn()
      } else if (code === 'reauth_required') {
        // The session is too old to approve. The shared re-authentication
        // dialog (H1/H2) handles this where it exists; without it, signing in
        // again is the proof, and it brings the person back here.
        setProblem(
          <>
            Confirm it is you before connecting an app.{' '}
            <button type="button" className="text-link underline" onClick={goToSignIn}>
              Sign in again
            </button>
          </>,
        )
      } else if (code === 'role_changed') {
        setProblem('Your access changed while this page was open. Review it again.')
        setView({ kind: 'loading' })
        await load(() => true)
      } else if (code === 'too_many_connections') {
        setProblem(
          <>
            You already have as many connected apps as are allowed. Disconnect an app on your{' '}
            <a href="/account" className="text-link underline">Account page</a> first.
          </>,
        )
      } else if (REFUSALS.has(code)) {
        setView({ kind: 'refused', message: REFUSALS.get(code) as string })
      } else {
        setProblem(extractError(err))
      }
    } finally {
      setBusy(false)
    }
  }

  async function cancel() {
    setProblem(null)
    setBusy(true)
    try {
      const { redirect_to } = await denyConsent(handle)
      follow(redirect_to, 'cancelled')
    } catch (err) {
      const code = extractErrorCode(err)
      if (REFUSALS.has(code)) setView({ kind: 'refused', message: REFUSALS.get(code) as string })
      else setProblem(extractError(err))
    } finally {
      setBusy(false)
    }
  }

  async function signOut() {
    await logout().catch(() => {})
    clearUser()
    goToSignIn()
  }

  return (
    <main className="flex min-h-screen items-start justify-center bg-canvas px-3 py-16">
      <Card className="w-full max-w-md">
        <CardHeader>
          <h1 className="text-xl font-semibold leading-tight tracking-tight wrap-anywhere">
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
              onCancel={() => void cancel()}
              onSignOut={() => void signOut()}
            />
          )}
        </CardContent>
      </Card>
    </main>
  )
}

function ErrorRequest({ data }: { data: ConnectRequestError }) {
  const link = webUrl(data.return_to)
  return (
    <>
      <p role="alert">
        {REQUEST_ERRORS.get(data.error) ?? REQUEST_ERROR_FALLBACK} Nothing was connected.
      </p>
      {link !== null ? (
        <p>
          <a href={link} rel="noreferrer noopener" className="font-medium text-link underline wrap-anywhere">
            Return to {data.return_host}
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
  const loopback = d.redirect.kind === 'loopback'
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
        {loopback ? (
          <>
            <p>
              After you allow it, you go back to <strong className="font-bold text-fg">an app on this computer</strong>.
            </p>
            <p
              role="note"
              className="rounded border border-warning-border bg-warning-soft px-3 py-2 text-warning-fg-strong"
            >
              Only continue if you started this from an app on this computer just now. A website
              cannot use this connection, but any program on this computer can claim to be this app.
            </p>
          </>
        ) : (
          <p>
            After you allow it, you go back to <Host host={d.redirect.host} domain={d.redirect.registrable_domain} />.
          </p>
        )}
        <details>
          <summary className="cursor-pointer text-fg-muted">Details</summary>
          <p className="mt-1 text-xs text-fg-muted wrap-anywhere">{d.redirect.uri}</p>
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
        Signed in as {d.you.display_name} ({d.you.email}). Not you?{' '}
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

      <div className="flex gap-2">
        <Button type="button" className="flex-1" disabled={locked} onClick={p.onAllow}>
          Allow
        </Button>
        <Button type="button" variant="outline" className="flex-1" disabled={locked} onClick={p.onCancel}>
          Cancel
        </Button>
      </div>
    </>
  )
}
