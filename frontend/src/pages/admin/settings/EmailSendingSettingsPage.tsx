import { Fragment, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  getSMTP,
  removeSMTP,
  saveSMTP,
  setSending,
  testSMTP,
  type SMTPDraft,
  type SMTPSecurity,
  type SMTPTestResult,
  type SMTPView,
} from '@/api/admin'
import { extractError, extractErrorCode } from '@/api/client'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { useAuthStore } from '@/store/auth'
import { Section, SettingRow, StepUpMark, Toggle } from '@/pages/admin/settings/primitives'
import { SettingsPageShell } from '@/pages/admin/settings/SettingsPageShell'
import { EMAIL_DESCRIPTION, EMAIL_TABS, EMAIL_TITLE } from '@/pages/admin/settings/emailTabs'
import { useLeaveGuard } from '@/pages/admin/settings/useLeaveGuard'

// System -> Email -> Sending (#872). The server's view is the form; the edits
// are kept on top of it, so the form is never dirty on load and a refetch
// shows through. Every write answers with the new view.

const SMTP_KEY = ['admin', 'email', 'smtp']
type Form = Omit<SMTPDraft, 'port'> & { port: string }

const TOUCH = 'pointer-coarse:min-h-11'
// Password managers stay out of every box on this page.
const NO_MANAGER = {
  'data-1p-ignore': true,
  'data-lpignore': 'true',
  'data-bwignore': 'true',
  'data-form-type': 'other',
} as const

const SECURITY_LABEL: Record<SMTPSecurity, string> = {
  auto: 'Auto (recommended)',
  starttls: 'STARTTLS required',
  tls: 'TLS from the start',
  none: 'None (private network only)',
}

// A refusal's code names the field it is about; the server's sentence goes
// under that field.
const FIELD_OF: Partial<Record<string, keyof Form>> = {
  invalid_smtp_host: 'host',
  smtp_address_refused: 'host',
  smtp_none_needs_private: 'host',
  invalid_smtp_port: 'port',
  invalid_smtp_from: 'from',
  invalid_smtp_user: 'user',
  invalid_smtp_password: 'password',
  smtp_password_required: 'password',
  invalid_smtp_security: 'security',
  smtp_credentials_need_tls: 'security',
}

const STAGE_SENTENCE: Partial<Record<SMTPTestResult['stage'], (host: string) => string>> = {
  connect: (h) => `Could not connect to ${h}. Check the host and port.`,
  tls: () => 'The connection could not be encrypted. Check the port and the encryption.',
  auth: () => 'Signing in failed. Check the user name and password.',
  mail_from: () => 'The from address was not accepted.',
  rcpt: () => 'The address the test goes to was not accepted.',
  data: () => 'The message was not accepted.',
}

// A refused proof is the person cancelling the dialog, not a fault to show.
function errText(err: unknown): string {
  return extractErrorCode(err) === 'reauth_required' ? '' : extractError(err)
}

function statusLine(v: SMTPView): { text: string; good: boolean } {
  const missing = v.environment.missing
  if (missing.length > 0) {
    const names = missing.join(' and ')
    return {
      text: `No email is sent: ${names} ${missing.length === 1 ? 'is' : 'are'} not set in the server's environment (docker/.env). Set ${missing.length === 1 ? 'it' : 'them'} there and restart the server.`,
      good: false,
    }
  }
  if (v.source === 'none' && v.enabled) {
    return { text: 'Email is not set up, so nothing is sent. Sending starts when you save a mail server below.', good: false }
  }
  if (v.source === 'none') {
    return {
      text: 'Email is not set up, and sending is off. After you save a mail server, sending stays off until you switch it on.',
      good: false,
    }
  }
  if (!v.enabled) {
    return { text: 'Sending is off. Sign-up, guest links, password reset and copy recipients do not work until it is on again.', good: false }
  }
  if (v.password_unreadable) {
    return { text: 'Email is failing: the saved password cannot be read. Enter it again below.', good: false }
  }
  return { text: `Email is sent through ${v.config.host}.`, good: v.on }
}

// Sign-in is only mentioned when the configuration has a user name: a relay
// without sign-in is not a fault.
function connectionLine(r: SMTPTestResult, hasUser: boolean): string {
  const how = r.tls === 'none' ? 'The connection was not encrypted' : `The connection was encrypted (${r.tls === 'implicit' ? 'TLS' : 'STARTTLS'})`
  if (!hasUser) return `${how}.`
  return `${how}${r.authenticated ? ' and signed in.' : ' and not signed in.'}`
}

// What the form sends. A password key only when the box was touched: undefined
// keeps the saved one, '' removes it.
function toDraft(f: Form): SMTPDraft {
  const d: SMTPDraft = {
    host: f.host,
    port: /^\d+$/.test(f.port) ? Number(f.port) : 0,
    user: f.user,
    from: f.from,
    security: f.security,
  }
  if (f.password !== undefined) d.password = f.password
  return d
}

export function EmailSendingSettingsPage() {
  const query = useQuery({ queryKey: SMTP_KEY, queryFn: getSMTP })
  return (
    <SettingsPageShell title={EMAIL_TITLE} description={EMAIL_DESCRIPTION} tabs={EMAIL_TABS}>
      {query.data ? (
        <Screen view={query.data} />
      ) : query.isError ? (
        <QueryError query={query} what="the mail server settings" />
      ) : (
        <div className="flex justify-center py-12"><Spinner /></div>
      )}
    </SettingsPageShell>
  )
}

function Screen({ view }: { view: SMTPView }) {
  const qc = useQueryClient()
  const me = useAuthStore((s) => s.user?.email ?? '')
  const [edits, setEdits] = useState<Partial<Form>>({})
  const [confirming, setConfirming] = useState(false)
  const [to, setTo] = useState(me)
  const statusRef = useRef<HTMLParagraphElement>(null)

  const stored: Form = { ...view.config, port: String(view.config.port) }
  const form: Form = { ...stored, ...edits }
  const env = view.source === 'environment'
  const dirty = !env && (Object.keys(edits) as (keyof Form)[]).some((k) => edits[k] !== stored[k])
  const guard = useLeaveGuard({ dirty })

  // A value typed back to what is saved is not an edit.
  const edit = <K extends keyof Form>(k: K, v: Form[K]) =>
    setEdits((now) => {
      const next = { ...now, [k]: v } as Partial<Form>
      if (v === stored[k]) delete next[k]
      return next
    })

  // Every write answers with the new view.
  function applied(v: SMTPView) {
    qc.setQueryData(SMTP_KEY, v)
    void qc.invalidateQueries({ queryKey: ['security-warnings'] })
    void qc.invalidateQueries({ queryKey: ['site-config'] })
  }
  // A failed write or test: the server may have committed, so read it again.
  function failed(err: unknown) {
    const f = FIELD_OF[extractErrorCode(err)]
    if (f) document.getElementById(`smtp-${f}`)?.focus()
    void qc.invalidateQueries({ queryKey: SMTP_KEY })
  }

  const save = useMutation({
    mutationFn: (sent: Partial<Form>) => saveSMTP(toDraft({ ...stored, ...sent })),
    onSuccess: (v, sent) => {
      applied(v)
      // Drop what was sent; a field typed during the save keeps its edit.
      setEdits((now) => {
        const rest = { ...now }
        for (const k of Object.keys(sent) as (keyof Form)[]) if (now[k] === sent[k]) delete rest[k]
        return rest
      })
    },
    onError: failed,
  })
  const sending = useMutation({
    mutationFn: (enabled: boolean) => setSending(enabled),
    onSuccess: applied,
    onError: failed,
  })
  const remove = useMutation({
    mutationFn: () => removeSMTP(),
    onSuccess: (v) => {
      applied(v)
      setEdits({})
      save.reset()
      test.reset()
      setConfirming(false)
    },
    onError: failed,
  })
  const test = useMutation({
    mutationFn: (v: { to: string; host: string; user: string; draft?: SMTPDraft }) => testSMTP(v.to, v.draft),
    onError: failed,
  })

  function saveForm(e: React.FormEvent) {
    e.preventDefault()
    if (test.isError) test.reset()
    save.mutate(edits)
  }
  function sendTest(e: React.FormEvent) {
    e.preventDefault()
    if (save.isError) save.reset()
    test.mutate({ to, host: form.host, user: form.user, draft: dirty ? toDraft(form) : undefined })
  }
  function openRemove() {
    remove.reset()
    setConfirming(true)
  }

  // The refusal of the last save or test. Only one is shown: starting one
  // resets the other.
  const refused = save.error ?? test.error
  const refusedField = refused ? FIELD_OF[extractErrorCode(refused)] : undefined
  const refusedMsg = refusedField && refused ? extractError(refused) : ''
  const err = (f: keyof Form) => (refusedField === f ? refusedMsg : '')
  const describe = (f: keyof Form, hint: boolean) =>
    [hint ? `smtp-${f}-hint` : '', err(f) ? `smtp-${f}-error` : ''].filter(Boolean).join(' ') || undefined
  const errorLine = (f: keyof Form) =>
    err(f) ? <p id={`smtp-${f}-error`} role="alert" className="text-sm text-danger-fg">{err(f)}</p> : null
  const hintLine = (f: keyof Form, text: string) => <p id={`smtp-${f}-hint`} className="text-sm text-fg-faint">{text}</p>

  const otherSaveErr = save.error && !FIELD_OF[extractErrorCode(save.error)] ? errText(save.error) : ''
  const testCode = test.error ? extractErrorCode(test.error) : ''
  const otherTestErr = test.error && !FIELD_OF[testCode]
    ? testCode === 'rate_limited'
      ? 'Too many tests. Wait up to 10 minutes, then try again.'
      : testCode === 'email_not_configured'
        ? 'Save a mail server above first, then send the test.'
        : errText(test.error)
    : ''

  const status = statusLine(view)
  const r = test.data
  const tested = test.variables

  // A password box's hint: the first that applies.
  const pw = form.password === ''
    ? { text: 'The saved password is removed when you save.', action: 'Keep password', run: () => edit('password', undefined) }
    : view.password_unreadable
      ? { text: 'The saved password cannot be read. Enter it again.', action: 'Remove password', run: () => edit('password', '') }
      : view.password_set
        ? { text: 'A password is saved. Leave this empty to keep it. If you change the host or port, enter it again.', action: 'Remove password', run: () => edit('password', '') }
        : null

  return (
    <div className="space-y-6">
      <Section title="Sending">
        <SettingRow
          label="Send email"
          description="While this is off, no email is sent, and what would have been sent is not sent later."
        >
          <div className="flex items-center gap-3">
            <StepUpMark />
            <Toggle
              checked={view.enabled}
              onChange={(v) => { if (!sending.isPending) sending.mutate(v) }}
            />
          </div>
        </SettingRow>
        <div className="space-y-2 px-5 pt-3 pb-4">
          <p ref={statusRef} tabIndex={-1} role="status" className={`wrap-anywhere text-sm ${status.good ? 'text-success-fg' : 'text-warning-fg'}`}>
            {status.text}
          </p>
          {!!sending.error && errText(sending.error) && <p role="alert" className="text-sm text-danger-fg">{errText(sending.error)}</p>}
        </div>
      </Section>

      {env ? (
        <Section title="Mail server">
          <div className="space-y-4 px-5 py-4">
            <p className="text-sm text-fg-muted">Managed by the server's environment (docker/.env). Change it there and restart.</p>
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-sm">
              {([
                ['Host', view.config.host || 'Not set'],
                ['Port', String(view.config.port)],
                ['Encryption', view.config.security === 'auto' ? 'Auto' : SECURITY_LABEL[view.config.security]],
                ['User name', view.config.user || 'None'],
                ['Password', view.password_set ? 'Set in the environment' : 'None'],
                ['From address', view.config.from || 'Not set'],
              ] as const).map(([k, v]) => (
                <Fragment key={k}>
                  <dt className="text-fg-faint">{k}</dt>
                  <dd className="wrap-anywhere text-fg">{v}</dd>
                </Fragment>
              ))}
            </dl>
            {view.stored_overridden && (
              <div className="space-y-3 rounded-md bg-muted px-4 py-3 text-sm text-fg-muted">
                <p className="wrap-anywhere">
                  Saved settings, not in use: the environment overrides them ({view.stored.host ?? 'no host'}, password{' '}
                  {view.stored.password_set ? 'saved' : 'not saved'}).
                </p>
                <Button type="button" variant="outline" className={TOUCH} onClick={openRemove}>
                  Clear saved settings
                </Button>
              </div>
            )}
          </div>
        </Section>
      ) : (
        <Section title="Mail server">
          <form noValidate onSubmit={saveForm} className="space-y-4 px-5 py-4">
            {view.environment.ignored.length > 0 && (
              <p className="text-sm text-warning-fg">
                {view.environment.ignored.join(' and ')} {view.environment.ignored.length === 1 ? 'is' : 'are'} set in the
                environment but not used, because SMTP_HOST and SMTP_FROM are not set there.
              </p>
            )}

            <div className="grid gap-4 sm:grid-cols-[1fr_auto]">
              <div className="space-y-1.5">
                <Label htmlFor="smtp-host">Host</Label>
                <Input
                  id="smtp-host"
                  name="smtp-server"
                  className={TOUCH}
                  placeholder="smtp.example.com"
                  autoComplete="off"
                  {...NO_MANAGER}
                  value={form.host}
                  aria-invalid={err('host') ? true : undefined}
                  aria-describedby={describe('host', false)}
                  onChange={(e) => edit('host', e.target.value)}
                />
                {errorLine('host')}
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="smtp-port">Port</Label>
                <Input
                  id="smtp-port"
                  className={`${TOUCH} w-24`}
                  inputMode="numeric"
                  maxLength={5}
                  autoComplete="off"
                  {...NO_MANAGER}
                  value={form.port}
                  aria-invalid={err('port') ? true : undefined}
                  aria-describedby={describe('port', false)}
                  onChange={(e) => edit('port', e.target.value)}
                />
                {errorLine('port')}
              </div>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="smtp-security">Encryption</Label>
              <Select
                id="smtp-security"
                className={TOUCH}
                autoComplete="off"
                {...NO_MANAGER}
                value={form.security}
                aria-invalid={err('security') ? true : undefined}
                aria-describedby={describe('security', true)}
                onChange={(e) => edit('security', e.target.value as SMTPSecurity)}
              >
                {(Object.keys(SECURITY_LABEL) as SMTPSecurity[]).map((s) => (
                  <option key={s} value={s}>{SECURITY_LABEL[s]}</option>
                ))}
              </Select>
              {hintLine('security', 'Auto uses TLS on port 465 and STARTTLS on any other port. A user name or password is never sent unencrypted.')}
              {errorLine('security')}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="smtp-user">User name</Label>
              <Input
                id="smtp-user"
                name="smtp-account"
                className={TOUCH}
                autoComplete="off"
                {...NO_MANAGER}
                value={form.user}
                aria-invalid={err('user') ? true : undefined}
                aria-describedby={describe('user', true)}
                onChange={(e) => edit('user', e.target.value)}
              />
              {hintLine('user', 'Leave empty if the server needs no sign-in.')}
              {errorLine('user')}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="smtp-password">Password</Label>
              <Input
                id="smtp-password"
                name="smtp-secret"
                type="password"
                className={TOUCH}
                autoComplete="new-password"
                {...NO_MANAGER}
                value={form.password ?? ''}
                aria-invalid={err('password') ? true : undefined}
                aria-describedby={describe('password', pw !== null)}
                onChange={(e) => edit('password', e.target.value || undefined)}
              />
              {pw && (
                <div className="flex flex-wrap items-center gap-3">
                  <p id="smtp-password-hint" className="text-sm text-fg-faint">{pw.text}</p>
                  <Button type="button" variant="outline" size="sm" className={TOUCH} onClick={pw.run}>
                    {pw.action}
                  </Button>
                </div>
              )}
              {errorLine('password')}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="smtp-from">From address</Label>
              <Input
                id="smtp-from"
                className={TOUCH}
                placeholder="help@example.com"
                autoComplete="off"
                {...NO_MANAGER}
                value={form.from}
                aria-invalid={err('from') ? true : undefined}
                aria-describedby={describe('from', true)}
                onChange={(e) => edit('from', e.target.value)}
              />
              {hintLine('from', 'The sender people see. A name is allowed: Help Desk <help@example.com>.')}
              {errorLine('from')}
            </div>

            <div className="flex flex-wrap items-center gap-3">
              <Button type="submit" className={TOUCH} disabled={!dirty || save.isPending}>
                {save.isPending ? 'Saving…' : 'Save'}
              </Button>
              <StepUpMark />
              {view.source === 'settings' && (
                <Button type="button" variant="outline" className={TOUCH} onClick={openRemove}>
                  Remove these settings
                </Button>
              )}
              {otherSaveErr && <p role="alert" className="text-sm text-danger-fg">{otherSaveErr}</p>}
              {save.isSuccess && !dirty && <p role="status" className="text-sm text-success-fg">Saved.</p>}
            </div>
          </form>
        </Section>
      )}

      <Section title="Send a test">
        <form onSubmit={sendTest} className="space-y-4 px-5 py-4">
          <p className="text-sm text-fg-muted">
            Sends one short message, even while sending is off.
            {!env && ' It uses the settings above as they are now, saved or not.'}
          </p>
          <div className="space-y-1.5">
            <Label htmlFor="smtp-test-to">Send to</Label>
            <Input
              id="smtp-test-to"
              type="email"
              required
              className={`${TOUCH} sm:max-w-sm`}
              autoComplete="off"
              {...NO_MANAGER}
              value={to}
              onChange={(e) => setTo(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" className={TOUCH} disabled={test.isPending}>
              {test.isPending ? 'Sending…' : 'Send test'}
            </Button>
            <StepUpMark />
            {otherTestErr && <p role="alert" className="text-sm text-danger-fg">{otherTestErr}</p>}
          </div>
          <div role="status" className="space-y-1 text-sm wrap-anywhere">
            {r && tested && (
              r.ok ? (
                <>
                  <p className="text-success-fg">{tested.host} accepted the message for {tested.to}. Check that it arrives.</p>
                  <p className="text-fg-muted">{connectionLine(r, tested.user !== '')}</p>
                </>
              ) : (
                <>
                  <p className="text-danger-fg">{STAGE_SENTENCE[r.stage]?.(tested.host)}</p>
                  {r.message && <p className="text-fg-muted">Details: {r.message}</p>}
                  {r.stage !== 'connect' && r.stage !== 'tls' && (r.tls !== 'none' || r.code !== null) && (
                    <p className="text-fg-muted">{connectionLine(r, tested.user !== '')}</p>
                  )}
                </>
              )
            )}
          </div>
        </form>
      </Section>

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={env ? 'Clear the saved settings?' : 'Remove these settings?'}
        description={env
          ? 'Email keeps going through the server set in the environment. The saved password is deleted too.'
          : 'No email is sent until a mail server is set up again. The saved password is deleted too.'}
        confirmLabel={env ? 'Clear settings' : 'Remove settings'}
        destructive
        isPending={remove.isPending}
        error={remove.error ? errText(remove.error) : undefined}
        onCloseAutoFocus={(e) => {
          // The button that opened this is gone: the focus goes to where email now stands.
          if (remove.isSuccess) {
            e.preventDefault()
            statusRef.current?.focus()
          }
        }}
        onConfirm={() => remove.mutate()}
      />
      {guard}
    </div>
  )
}
