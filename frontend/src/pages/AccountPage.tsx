import { useEffect, useId, useRef, useState } from 'react'
import { isAxiosError } from 'axios'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRoundIcon, SmartphoneIcon, LockIcon, LogOutIcon, TrashIcon } from 'lucide-react'
import { changePassword, enrollMFAStart, enrollMFAConfirm, verifyMFA } from '@/api/auth'
import { revokeAllSessions } from '@/api/sessions'
import {
  addPasskey,
  listPasskeys,
  prepareRegistration,
  registrationUsable,
  removePasskey,
  signInWithPasskey,
  browserSupportsPasskeys,
  wasCancelled,
  REGISTRATION_MAX_AGE_MS,
  type Passkey,
  type PreparedRegistration,
} from '@/api/passkeys'
import type { PasskeyAddResult } from '@/api/types'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ApiKeysSection } from '@/components/ApiKeysSection'
import { ConnectedAppsSection } from '@/components/ConnectedAppsSection'
import { showsApiKeys } from '@/lib/apiKeysSection'
import { listMyAPIKeys } from '@/api/apikeys'
import { AppearanceSection } from '@/components/AppearanceSection'
import { EmailNotificationsSection } from '@/components/EmailNotificationsSection'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useAuthStore } from '@/store/auth'
import { clearDismissedNotices } from '@/lib/noticeDismissal'
import { forgetReturnTo } from '@/lib/returnTo'
import { forgetCCLink } from '@/lib/ccLink'
import { MY_CONNECTIONS_KEY, useMyConnections } from '@/lib/useMyConnections'
import { useFactorChangeNotice } from '@/lib/useFactorChangeNotice'
import { flagArgs } from '@/lib/factorFlags'
import {
  LAST_FACTOR_REQUIRED_HINT, OWN_PASSKEY_LINE, PASSWORD_ONLY_LINE, REPLACE_LINE, refusalCopy,
} from '@/lib/factorChangeCopy'
import { openMfaCleanup } from '@/lib/mfaCleanup'
import { openEnrolNow } from '@/lib/enrolNow'
import { AppsBox, SessionsBox } from '@/components/FactorBoxes'
import { EndUnverifiedControl, FactorChangeNotice } from '@/components/FactorChangeNotice'

// Everything a signed-in person can change about their own sign-in, in one
// place. Before this existed there was nowhere to do any of it: enrolment
// happened only as a forced step mid-login, and `changePassword` had sat in
// the API client with no caller at all, against a working endpoint.

function Section({
  icon,
  title,
  description,
  children,
}: {
  icon: React.ReactNode
  title: string
  description: string
  children: React.ReactNode
}) {
  return (
    <section className="rounded-lg border bg-card">
      <div className="flex items-start gap-3 border-b p-4">
        <div className="mt-0.5 text-fg-faint">{icon}</div>
        <div className="min-w-0">
          <h2 className="text-sm font-semibold text-fg">{title}</h2>
          <p className="mt-0.5 text-xs text-fg-faint">{description}</p>
        </div>
      </div>
      <div className="p-4">{children}</div>
    </section>
  )
}

function Notice({ kind, children }: { kind: 'error' | 'ok'; children: React.ReactNode }) {
  if (!children) return null
  return (
    <p
      role={kind === 'error' ? 'alert' : 'status'}
      className={
        kind === 'error'
          ? 'mt-3 text-sm text-danger-fg'
          : 'mt-3 text-sm text-success-fg'
      }
    >
      {children}
    </p>
  )
}

// ── Proving the factor you already have ──────────────────────────────────────

// Adding or removing a second factor needs a session that has proved one, and
// a login that asked for nothing has not (MFA off instance-wide, an SSO
// provider that did not assert MFA, a session older than the rule). The server
// says so with 403 `mfa_required`. The verify routes it points to were only
// reachable from the login screen, so these people read "verify first" with
// nowhere to do it (#336).
//
// Two routes, both already there: the TOTP code and the passkey ceremony the
// login page uses. Which are offered follows what the account holds — a code
// field for someone with no authenticator app is a dead end.

function StepUpPanel({ onCancel, onVerified }: { onCancel: () => void; onVerified: () => void }) {
  const user = useAuthStore((s) => s.user)
  const supported = browserSupportsPasskeys()
  const passkeys = useQuery({ queryKey: ['passkeys'], queryFn: listPasskeys, enabled: supported })
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const titleId = useId()
  const codeId = useId()

  const hasCode = !!user?.mfa_enabled
  const hasPasskey = supported && (passkeys.data?.length ?? 0) > 0

  async function prove(run: () => Promise<unknown>) {
    setError('')
    setBusy(true)
    try {
      await run()
    } catch (err) {
      // Dismissing the browser prompt is a choice, not a failure.
      if (!wasCancelled(err)) setError(extractError(err))
      setBusy(false)
      return
    }
    setBusy(false)
    onVerified()
  }

  return (
    <div
      role="group"
      aria-labelledby={titleId}
      className="mt-4 space-y-3 rounded-md border border-warning-border bg-warning-soft p-3"
    >
      <div>
        <h3 id={titleId} className="text-sm font-semibold text-fg">
          Verify your second factor
        </h3>
        <p className="mt-0.5 text-xs text-fg-muted">
          This account already has a second factor. Verify with it before changing it, and what you
          were doing will carry on.
        </p>
      </div>

      {hasCode && (
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            void prove(() => verifyMFA(code))
          }}
        >
          <div className="min-w-[12rem] flex-1">
            <label htmlFor={codeId} className="mb-1 block text-xs font-medium text-fg-soft">
              Code from your authenticator app
            </label>
            <Input
              id={codeId}
              inputMode="numeric"
              maxLength={6}
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              required
            />
          </div>
          <Button type="submit" disabled={busy}>
            {busy ? 'Verifying…' : 'Verify'}
          </Button>
        </form>
      )}

      {hasPasskey && (
        <Button
          type="button"
          variant={hasCode ? 'outline' : 'default'}
          disabled={busy}
          onClick={() => void prove(signInWithPasskey)}
        >
          Verify with a passkey
        </Button>
      )}

      {!hasCode && !hasPasskey && !passkeys.isLoading && (
        <p className="text-sm text-fg-muted">
          There is nothing here to verify with. Ask an administrator to reset your second factor.
        </p>
      )}

      <Notice kind="error">{error}</Notice>
      <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
        Cancel
      </Button>
    </div>
  )
}

/**
 * Lets a section hand a refused factor change to the panel above.
 *
 * `offer` is for an onError: when the failure is `mfa_required` it opens the
 * panel and keeps `retry` to run once the factor is proved, and says so by
 * returning true. Any other failure is the caller's to show.
 */
function useStepUp() {
  const [again, setAgain] = useState<(() => void) | null>(null)
  return {
    offer(err: unknown, retry: () => void): boolean {
      if (extractErrorCode(err) !== 'mfa_required') return false
      setAgain(() => retry)
      return true
    },
    panel: again && (
      <StepUpPanel
        onCancel={() => setAgain(null)}
        onVerified={() => {
          setAgain(null)
          again()
        }}
      />
    ),
  }
}

// ── The box: also end the connected apps ─────────────────────────────────────

// Ticked to begin with: somebody who changes a password, or ends every
// session, is usually doing it because something may be wrong, and an app that
// keeps working through that is the thing they would least expect.
function DisconnectAppsBox({ id, checked, onChange }: { id: string; checked: boolean; onChange: (v: boolean) => void }) {
  const hint = `${id}-hint`
  return (
    <div className="flex items-start gap-2">
      <input
        id={id}
        type="checkbox"
        aria-describedby={hint}
        className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
      />
      <div className="text-sm">
        <label htmlFor={id} className="font-medium text-fg">Also disconnect connected apps</label>
        <p id={hint} className="text-xs text-fg-faint">
          AI assistants you allowed to act as you stop working at once, and ask you again to reconnect.
        </p>
      </div>
    </div>
  )
}

// ── Password ──────────────────────────────────────────────────────────────────

function PasswordSection() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [done, setDone] = useState(false)
  const qc = useQueryClient()
  // Offered while connecting is on or an app is still held (see useMyConnections).
  // Nothing about it is sent otherwise, as before.
  const apps = useMyConnections()
  const [disconnectApps, setDisconnectApps] = useState(true)
  const boxId = useId()
  // What the last change did, for the sentence after it.
  const [endedApps, setEndedApps] = useState(false)

  const change = useMutation({
    mutationFn: () => (apps.involved ? changePassword(current, next, disconnectApps) : changePassword(current, next)),
    onSuccess: () => {
      setEndedApps(apps.involved && disconnectApps && apps.list.length > 0)
      if (apps.involved && disconnectApps) void qc.invalidateQueries({ queryKey: MY_CONNECTIONS_KEY })
      setDone(true)
      setCurrent('')
      setNext('')
      setConfirm('')
    },
    onError: (err) => setError(extractError(err)),
  })

  function submit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    setDone(false)
    // Caught here rather than at the server, which has no way to know what
    // was typed the second time.
    if (next !== confirm) {
      setError('The new passwords do not match.')
      return
    }
    change.mutate()
  }

  return (
    <Section
      icon={<LockIcon className="h-4 w-4" />}
      title="Password"
      description="Only applies to accounts that sign in with a password. If you sign in through your organisation, change it there."
    >
      <form onSubmit={submit} className="max-w-sm space-y-3">
        <div>
          <label htmlFor="current-password" className="mb-1 block text-xs font-medium text-fg-soft">
            Current password
          </label>
          <Input
            id="current-password"
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
            required
          />
        </div>
        <div>
          <label htmlFor="new-password" className="mb-1 block text-xs font-medium text-fg-soft">
            New password
          </label>
          <Input
            id="new-password"
            type="password"
            autoComplete="new-password"
            value={next}
            onChange={(e) => setNext(e.target.value)}
            required
          />
        </div>
        <div>
          <label htmlFor="confirm-password" className="mb-1 block text-xs font-medium text-fg-soft">
            Confirm new password
          </label>
          <Input
            id="confirm-password"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            required
          />
        </div>
        {apps.involved && <DisconnectAppsBox id={boxId} checked={disconnectApps} onChange={setDisconnectApps} />}
        <Button type="submit" disabled={change.isPending}>
          {change.isPending ? 'Changing…' : 'Change password'}
        </Button>
        <Notice kind="error">{error}</Notice>
        {done && <Notice kind="ok">{endedApps ? 'Password changed. Your connected apps were disconnected.' : 'Password changed.'}</Notice>}
      </form>
    </Section>
  )
}

// ── Passkeys ──────────────────────────────────────────────────────────────────

/**
 * How a key is described when its owner did not name it.
 *
 * Its transports and its age, never its AAGUID: the model is recorded at
 * registration and putting it on screen would turn "a key" into "a YubiKey 5
 * NFC", which is a detail about the person's hardware that the list does not
 * need to disclose.
 */
function labelFor(p: Passkey): string {
  if (p.name) return p.name
  const t = p.transports?.length ? p.transports.join(', ') : 'unknown'
  return `Unnamed key (${t})`
}

function PasskeyRow({ p, onRemove }: { p: Passkey; onRemove: (p: Passkey) => void }) {
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-3">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="truncate text-sm font-medium text-fg" title={labelFor(p)}>{labelFor(p)}</span>
          {/* backup_eligible, not backup_state: a key that CAN sync and
              currently is not is still a synced credential, and that is the
              distinction the phishing-resistance claim turns on. */}
          <Badge variant={p.backup_eligible ? 'secondary' : 'success'}>
            {p.backup_eligible ? 'Synced' : 'This device only'}
          </Badge>
        </div>
        <p className="mt-0.5 text-xs text-fg-faint">
          Added {new Date(p.created_at).toLocaleDateString()}
          {' · '}
          {p.last_used_at ? `last used ${new Date(p.last_used_at).toLocaleDateString()}` : 'never used'}
        </p>
      </div>
      <Button
        variant="ghost"
        size="sm"
        className="text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
        onClick={() => onRemove(p)}
        aria-label={`Remove ${labelFor(p)}`}
      >
        <TrashIcon className="h-4 w-4" />
      </Button>
    </li>
  )
}

type Flags = { sessions: boolean; apps: boolean }
// The panel shown after a step-up, until the passkey is added (#632). prepared
// is null while nothing usable is held: "Prepare again" fetches, and the next
// click creates.
type AfterVerify = { prepared: PreparedRegistration | null; preparing: boolean }
const NO_FLAGS: Flags = { sessions: false, apps: false }

function PasskeySection() {
  const qc = useQueryClient()
  const apps = useMyConnections()
  const notice = useFactorChangeNotice()
  const [name, setName] = useState('')
  const [addApps, setAddApps] = useState(false)
  const [error, setError] = useState('')
  const [pending, setPending] = useState<Passkey | null>(null)
  const [flags, setFlags] = useState<Flags>(NO_FLAGS)
  const [removeError, setRemoveError] = useState('')
  const supported = browserSupportsPasskeys()
  const stepUp = useStepUp()
  const user = useAuthStore((s) => s.user)
  const setUser = useAuthStore((s) => s.setUser)

  const passkeys = useQuery({ queryKey: ['passkeys'], queryFn: listPasskeys, enabled: supported })

  // ── Adding a passkey (#632) ───────────────────────────────────────────────
  // Adding a key ends in navigator.credentials.create, and Safari refuses that
  // prompt unless it is started from a click. So after a step-up the page does
  // not add by itself: it fetches the options once, here, and waits for a click.
  // Nothing is fetched on page load or on a timer.
  const [afterVerify, setAfterVerify] = useState<AfterVerify | null>(null)
  const [adding, setAdding] = useState(false)
  const panelButton = useRef<HTMLButtonElement>(null)
  const [, setExpiry] = useState(0)
  const prepared = afterVerify?.prepared ?? null
  const usable = prepared !== null && registrationUsable(prepared)

  // Re-renders when the held options expire, so the label turns to "Prepare
  // again" without anyone clicking. It sends nothing; the click checks again.
  useEffect(() => {
    if (!prepared) return
    const t = setTimeout(
      () => setExpiry((n) => n + 1),
      Math.max(0, prepared.fetchedAt + REGISTRATION_MAX_AGE_MS + 1 - Date.now()),
    )
    return () => clearTimeout(t)
  }, [prepared])

  // Focus moves to the button once it can be used, and the panel says so. It
  // moves back to the button after a refusal too, because the button is
  // disabled while the browser is asked and loses focus then.
  const panelReady = afterVerify !== null && !afterVerify.preparing
  const [refocus, setRefocus] = useState(0)
  useEffect(() => {
    if (panelReady) panelButton.current?.focus()
  }, [panelReady, refocus])

  // The one fetch of the options: after a step-up, or on "Prepare again".
  async function prepare() {
    setError('')
    setAfterVerify({ prepared: null, preparing: true })
    try {
      setAfterVerify({ prepared: await prepareRegistration(), preparing: false })
    } catch (err) {
      if (stepUp.offer(err, () => void prepare())) {
        setAfterVerify(null)
        return
      }
      setAfterVerify({ prepared: null, preparing: false })
      setError(extractError(err))
    }
  }

  function addSucceeded(res: PasskeyAddResult) {
    // The list as it was before this key: the account's first factor if it
    // held no key and no authenticator. A first factor ends the sessions that
    // did not use a second step; a later add ends none.
    const first = !user?.mfa_enabled && (passkeys.data ?? []).length === 0
    notice.show({
      change: 'added', first, from: '', sessionsEnded: res.sessions_ended, sessionsBox: false, lastFactor: false,
      appsEnded: addApps && apps.list.length > 0,
    })
    setName('')
    setAddApps(false)
    // A passkey is a way to confirm it is you: the notice has done its job.
    if (user?.needs_backup_factor) setUser({ ...user, needs_backup_factor: false })
    void qc.invalidateQueries({ queryKey: ['passkeys'] })
  }

  // Adds from the form, or from the panel's button. With held options the
  // browser is asked before anything is awaited: addPasskey calls create on
  // its first line, so the click's user gesture is still live.
  function add(fromPanel: boolean) {
    if (afterVerify?.preparing) return
    setError('')
    // Checked now, not at render: a rotation elsewhere on the page does not re-render this section.
    const held = prepared && registrationUsable(prepared) ? prepared : undefined
    if (fromPanel && !held) {
      void prepare()
      return
    }
    const addFlags = flagArgs({ disconnectApps: addApps })
    setAdding(true)
    if (!held) {
      void addPlain(addFlags[0] ?? {})
      return
    }
    void settle(addPasskey(name.trim(), addFlags[0] ?? {}, held), held, afterVerify !== null)
  }

  // A plain add: the options are fetched inside the click, as they always were.
  // If a "Confirm it's you" proof was needed to fetch them, the browser is not
  // asked in this gesture (Safari would refuse it): the options are held and the
  // panel asks for one more click (#632).
  async function addPlain(opts: { disconnectApps?: boolean }) {
    let fetched: PreparedRegistration
    try {
      fetched = await prepareRegistration()
    } catch (err) {
      setAdding(false)
      if (!stepUp.offer(err, () => void prepare())) setError(extractError(err))
      return
    }
    if (fetched.proved) {
      setAdding(false)
      setAfterVerify({ prepared: fetched, preparing: false })
      return
    }
    await settle(addPasskey(name.trim(), opts, fetched), undefined, false)
  }

  async function settle(attempt: Promise<PasskeyAddResult>, held: PreparedRegistration | undefined, panelShowing: boolean) {
    try {
      addSucceeded(await attempt)
      setAfterVerify(null)
    } catch (err) {
      if (stepUp.offer(err, () => void prepare())) {
        setAfterVerify(null)
        return
      }
      // Finish was sent, so the server took the staged challenge: it is spent.
      // A browser refusal never reached finish, so the same options still stand.
      if (held && isAxiosError(err)) setAfterVerify({ prepared: null, preparing: false })
      // Dismissing the browser's prompt is a choice, not a failure. On the plain
      // path there is nothing to say; from the panel, say the key was not made.
      if (wasCancelled(err)) {
        if (panelShowing) {
          setError("The browser didn't create the passkey. Try again.")
          setRefocus((n) => n + 1)
        }
        return
      }
      setError(extractError(err))
    } finally {
      setAdding(false)
    }
  }

  const remove = useMutation({
    mutationFn: ({ p, f }: { p: Passkey; f: Flags }) =>
      removePasskey(p.id, ...flagArgs({ disconnectOtherSessions: f.sessions, disconnectApps: f.apps })),
    onSuccess: (res, { p, f }) => {
      void qc.invalidateQueries({ queryKey: ['passkeys'] })
      setPending(null)
      // The account's last factor went and this session's role requires one:
      // the sign-in page asks for a new one, and says so.
      if (res.mfa_enrollment_needed || res.passkey_enrollment_needed) {
        openEnrolNow(res.mfa_enrollment_needed ? 'enrol_now' : 'enrol_now_passkey')
        return
      }
      // This session was the one that signed in with the key, and is now left
      // needing a factor: the cleanup screen says what to do.
      if (res.caller_restricted) {
        openMfaCleanup({ removedPasskey: true })
        return
      }
      notice.show({
        change: 'removed',
        first: false,
        from: `"${labelFor(p)}"`,
        sessionsEnded: res.sessions_ended,
        sessionsBox: f.sessions,
        appsEnded: f.apps && apps.list.length > 0,
        lastFactor: (passkeys.data ?? []).length === 1 && !user?.mfa_enabled,
        secondStepAtNextSignIn: !!res.second_step_at_next_sign_in,
      })
    },
    onError: (err, { p, f }) => {
      // A role's rule, refused: the dialog says so and stays open, nothing is removed.
      const refusal = refusalCopy(extractErrorCode(err))
      if (refusal) {
        setRemoveError(refusal)
        return
      }
      setPending(null)
      if (stepUp.offer(err, () => remove.mutate({ p, f }))) return
      setError(extractError(err))
    },
  })

  // The server has passkeys off (#494). The list request is what says so, in
  // the same breath as every other passkey route, rather than a second
  // request that could disagree with it.
  if (extractErrorCode(passkeys.error) === 'passkeys_unavailable') {
    return (
      <Section
        icon={<KeyRoundIcon className="h-4 w-4" />}
        title="Passkeys"
        description="Sign in with your fingerprint, face, screen lock or a security key."
      >
        <p className="text-sm text-fg-faint">
          Passkeys are not available on this instance. Ask an administrator, who can see why under the
          security warnings.
        </p>
      </Section>
    )
  }

  if (!supported) {
    return (
      <Section
        icon={<KeyRoundIcon className="h-4 w-4" />}
        title="Passkeys"
        description="Sign in with your fingerprint, face, screen lock or a security key."
      >
        <p className="text-sm text-fg-faint">
          This browser does not support passkeys.
        </p>
      </Section>
    )
  }

  const list = passkeys.data ?? []

  function openRemove(p: Passkey) {
    setFlags(NO_FLAGS)
    setRemoveError('')
    setPending(p)
  }

  return (
    <Section
      icon={<KeyRoundIcon className="h-4 w-4" />}
      title="Passkeys"
      description="Sign in with your fingerprint, face, screen lock or a security key."
    >
      {passkeys.isLoading ? (
        <Spinner />
      ) : list.length === 0 ? (
        <p className="text-sm text-fg-faint">No passkeys yet.</p>
      ) : (
        <ul className="divide-y">
          {list.map((p) => (
            <PasskeyRow key={p.id} p={p} onRemove={openRemove} />
          ))}
        </ul>
      )}

      <form
        className="mt-4 flex flex-wrap items-end gap-2 border-t pt-4"
        onSubmit={(e) => {
          e.preventDefault()
          add(false)
        }}
      >
        <div className="min-w-[12rem] flex-1">
          <label htmlFor="passkey-name" className="mb-1 block text-xs font-medium text-fg-soft">
            Name this key
          </label>
          <Input
            id="passkey-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Work laptop"
          />
        </div>
        {apps.list.length > 0 && (
          <div className="w-full">
            <AppsBox apps={apps.list} checked={addApps} onChange={setAddApps} />
          </div>
        )}
        <Button type="submit" disabled={adding || !!afterVerify?.preparing}>
          {adding ? 'Waiting for your key…' : 'Add a passkey'}
        </Button>
      </form>
      {/* The status line stays mounted, so the panel's text arrives as a change to
          a live region rather than as new content (#632). */}
      <div className={afterVerify ? 'mt-4 space-y-2 rounded-md border border-success-border bg-success-soft p-3' : undefined}>
        <p role="status" className="text-xs text-fg-soft">
          {afterVerify
            ? afterVerify.preparing
              ? 'Verified. Getting the passkey ready…'
              : usable
                ? 'You are verified. Click the button to add the passkey.'
                : 'That took too long, or something changed on this page. Prepare the passkey again, then add it.'
            : ''}
        </p>
        {afterVerify && (
          <div className="flex gap-2">
            <Button
              ref={panelButton}
              type="button"
              disabled={afterVerify.preparing || adding}
              onClick={() => add(true)}
            >
              {adding
                ? 'Waiting for your key…'
                : afterVerify.preparing
                  ? 'Getting ready…'
                  : usable
                    ? 'Verified, add the passkey'
                    : 'Prepare again'}
            </Button>
            <Button type="button" variant="ghost" size="sm" disabled={adding} onClick={() => setAfterVerify(null)}>
              Cancel
            </Button>
          </div>
        )}
      </div>
      <Notice kind="error">{error}</Notice>
      {notice.outcome && <FactorChangeNotice outcome={notice.outcome} />}
      {stepUp.panel}

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) setPending(null)
        }}
        title="Remove this passkey?"
        description={
          pending ? (
            <>
              <p>{`"${labelFor(pending)}" will stop working for signing in. This cannot be undone.`}</p>
              <p className="mt-2">
                Other sessions that signed in with this passkey are signed out.
              </p>
              <p className="mt-2">{OWN_PASSKEY_LINE}</p>
              <p className="mt-2">{PASSWORD_ONLY_LINE}</p>
              {(passkeys.data ?? []).length === 1 && !user?.mfa_enabled && (
                <p className="mt-2">{LAST_FACTOR_REQUIRED_HINT}</p>
              )}
              <div className="mt-3 space-y-3">
                <SessionsBox checked={flags.sessions} onChange={(v) => setFlags({ ...flags, sessions: v })} />
                {apps.list.length > 0 && (
                  <AppsBox apps={apps.list} checked={flags.apps} onChange={(v) => setFlags({ ...flags, apps: v })} />
                )}
              </div>
            </>
          ) : undefined
        }
        confirmLabel="Remove"
        destructive
        isPending={remove.isPending}
        error={removeError || undefined}
        onConfirm={() => {
          if (pending) remove.mutate({ p: pending, f: flags })
        }}
      />
    </Section>
  )
}

// ── Authenticator app ─────────────────────────────────────────────────────────

function AuthenticatorSection() {
  const user = useAuthStore((s) => s.user)
  const setUser = useAuthStore((s) => s.setUser)
  const [starting, setStarting] = useState(false)
  const [secret, setSecret] = useState('')
  const [qr, setQR] = useState('')
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [sessions, setSessions] = useState(false)
  const [apps, setApps] = useState(false)
  const stepUp = useStepUp()
  const qc = useQueryClient()
  const held = useMyConnections()
  const notice = useFactorChangeNotice()
  // An account with an app is replacing it: the form says so and offers the sessions box.
  const replacing = !!user?.mfa_enabled

  const confirm = useMutation({
    mutationFn: () => enrollMFAConfirm(code, ...flagArgs({ disconnectOtherSessions: sessions, disconnectApps: apps })),
    onSuccess: (res) => {
      if (res.caller_restricted) {
        openMfaCleanup({ removedPasskey: false })
        return
      }
      // The first factor is an app added to an account that holds no passkey either.
      const passkeys = (qc.getQueryData<Passkey[]>(['passkeys']) ?? []).length
      notice.show({
        change: res.replaced ? 'replaced' : 'added',
        first: !res.replaced && passkeys === 0,
        from: 'your old authenticator app',
        sessionsEnded: res.sessions_ended,
        sessionsBox: sessions,
        appsEnded: apps && held.list.length > 0,
        lastFactor: false,
      })
      setSecret('')
      setQR('')
      setCode('')
      if (user) setUser({ ...user, mfa_enabled: true, needs_backup_factor: false })
    },
    onError: (err) => setError(extractError(err)),
  })

  async function start() {
    setError('')
    setStarting(true)
    try {
      const { secret, qr_data_url } = await enrollMFAStart()
      setSecret(secret)
      setQR(qr_data_url)
      // Each time the form opens, both boxes start unticked.
      setSessions(false)
      setApps(false)
    } catch (err) {
      if (!stepUp.offer(err, () => void start())) setError(extractError(err))
    } finally {
      setStarting(false)
    }
  }

  return (
    <Section
      icon={<SmartphoneIcon className="h-4 w-4" />}
      title="Authenticator app"
      description="A six-digit code from an app on your phone."
    >
      {user?.mfa_enabled && !secret ? (
        <div className="flex flex-wrap items-center gap-3">
          <Badge variant="success">Set up</Badge>
          <Button variant="outline" onClick={start} disabled={starting}>
            {starting ? 'Starting…' : 'Replace authenticator app'}
          </Button>
        </div>
      ) : secret ? (
        <form
          className="max-w-sm space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            setError('')
            confirm.mutate()
          }}
        >
          {replacing && (
            <>
              <p className="text-sm text-fg-muted">{REPLACE_LINE}</p>
              <p className="text-sm text-fg-muted">{PASSWORD_ONLY_LINE}</p>
            </>
          )}
          <p className="text-sm text-fg-muted">Scan this with your authenticator app:</p>
          {qr && <img src={qr} alt="Scan this code with your authenticator app" className="h-44 w-44" />}
          <p className="text-xs text-fg-faint">
            Or enter this code by hand: <code className="font-mono">{secret}</code>
          </p>
          <div>
            <label htmlFor="totp-code" className="mb-1 block text-xs font-medium text-fg-soft">
              Enter the six-digit code to finish
            </label>
            <Input
              id="totp-code"
              inputMode="numeric"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              required
            />
          </div>
          {replacing && <SessionsBox checked={sessions} onChange={setSessions} />}
          {held.list.length > 0 && <AppsBox apps={held.list} checked={apps} onChange={setApps} />}
          <Button type="submit" disabled={confirm.isPending}>
            {confirm.isPending ? 'Checking…' : replacing ? 'Finish replacing' : 'Finish setup'}
          </Button>
        </form>
      ) : (
        <Button variant="outline" onClick={start} disabled={starting}>
          {starting ? 'Starting…' : 'Set up an authenticator app'}
        </Button>
      )}
      <Notice kind="error">{error}</Notice>
      {notice.outcome && <FactorChangeNotice outcome={notice.outcome} />}
      {stepUp.panel}
    </Section>
  )
}

// ── Sign out everywhere ───────────────────────────────────────────────────────

// The server ends the apps and the sessions in one transaction: when it cannot,
// nothing ends. Say so: the person must not walk away believing they were
// signed out.
function signOutError(err: unknown): string {
  if (extractErrorCode(err) === 'apps_not_disconnected') {
    return 'Your connected apps could not be disconnected. Nobody was signed out: every session, and every app, still works. Try again, or disconnect the apps one by one under Connected apps.'
  }
  return extractError(err)
}

function SignOutEverywhereSection() {
  const clear = useAuthStore((s) => s.clear)
  const [open, setOpen] = useState(false)
  const user = useAuthStore((s) => s.user)
  // The same read the API keys section makes (one request), so the link is
  // offered exactly when that section is on the page.
  const keys = useQuery({ queryKey: ['me', 'api-keys'], queryFn: listMyAPIKeys, enabled: user !== null })
  const hasKeys = showsApiKeys(user, keys)
  const apps = useMyConnections()
  const [disconnectApps, setDisconnectApps] = useState(true)
  const boxId = useId()
  // The end-unverified action stays here after a factor change's step is closed.
  // Offered only when the account holds a second factor to be unverified against.
  const passkeys = useQuery({ queryKey: ['passkeys'], queryFn: listPasskeys, enabled: user !== null && browserSupportsPasskeys() })
  const hasSecondFactor = !!user?.mfa_enabled || (passkeys.data?.length ?? 0) > 0

  const revoke = useMutation({
    mutationFn: () => (apps.involved ? revokeAllSessions({ disconnectApps }) : revokeAllSessions()),
    onSuccess: () => {
      // Every session is gone, this one too: the same tidy-up as signing out.
      clearDismissedNotices()
      forgetReturnTo()
      forgetCCLink()
      clear()
      window.location.href = '/login'
    },
  })

  return (
    <Section
      icon={<LogOutIcon className="h-4 w-4" />}
      title="Sign out everywhere"
      description="For a session you did not end, or a device you no longer have."
    >
      {hasSecondFactor && (
        <div className="mb-4 space-y-2">
          <p className="text-xs text-fg-faint">
            Ends every session that did not use a second factor the account holds now, including this one if it did not.
          </p>
          <EndUnverifiedControl />
        </div>
      )}
      <Button
        variant="outline"
        onClick={() => {
          revoke.reset()
          // Ticked again each time it is asked, whatever it was left at.
          setDisconnectApps(true)
          setOpen(true)
        }}
      >
        Sign out everywhere
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => { if (!revoke.isPending) setOpen(next) }}
        title="Sign out everywhere?"
        description={
          <>
            Ends every session, including this one. API keys are not affected; manage them under{' '}
            {hasKeys ? (
              <a href="#api-keys" className="text-link underline" onClick={() => setOpen(false)}>API keys</a>
            ) : (
              'API keys'
            )}
            .
            {apps.involved && (
              <span className="mt-3 block">
                <DisconnectAppsBox id={boxId} checked={disconnectApps} onChange={setDisconnectApps} />
              </span>
            )}
          </>
        }
        confirmLabel="Sign out everywhere"
        destructive
        isPending={revoke.isPending}
        error={revoke.isError ? signOutError(revoke.error) : undefined}
        onConfirm={() => revoke.mutate()}
      />
    </Section>
  )
}

export function AccountPage() {
  const user = useAuthStore((s) => s.user)

  return (
    <Layout>
      <div className="space-y-6">
        <div>
          <h1 className="text-xl font-semibold text-fg">Your account</h1>
          <p className="mt-1 text-sm text-fg-faint">{user?.email}</p>
        </div>
        {user?.needs_backup_factor && (
          <div role="note" className="rounded-md border border-warning-border bg-warning-soft px-4 py-3 text-sm text-warning-fg-strong">
            Add an authenticator app or a passkey, so you can confirm it&apos;s you if your identity provider is unavailable.
          </div>
        )}
        <AppearanceSection />
        <EmailNotificationsSection />
        <PasswordSection />
        <PasskeySection />
        <AuthenticatorSection />
        <SignOutEverywhereSection />
        <ApiKeysSection />
        <ConnectedAppsSection />
      </div>
    </Layout>
  )
}
