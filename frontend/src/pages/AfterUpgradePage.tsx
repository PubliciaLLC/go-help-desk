import { useEffect, useRef, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { QueryError } from '@/components/QueryError'
import { getPostUpgrade, getSecurityWarnings, getSettings, updateSettings } from '@/api/admin'
import { getSettingsPolicy } from '@/api/settingsPolicy'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { LifetimeSlider } from '@/components/admin/LifetimeSlider'
import { GuestSizeSlider } from '@/components/admin/GuestSizeSlider'
import { shownAttachmentMaxMB } from '@/lib/attachmentLimit'
import { BoundedNumberInput } from '@/components/admin/BoundedNumberInput'
import { UPDATE_CHECK_DETAIL, UPDATE_CHECK_LABEL } from '@/lib/updateCheck'
import { GuestPositionGroup } from '@/pages/admin/settings/GuestPositionGroup'
import { guestLinksAllowed, guestPositionOf } from '@/pages/admin/settings/guestPosition'

// The one-time "after upgrading to 1.3.0" wizard, shown to the first
// administrator who signs in on an install that was upgraded (see
// lib/afterUpgrade.ts and the dashboard guard in router.tsx).
//
// Every value goes through the ordinary PATCH /admin/settings, so the server's
// validation and its session-only rules apply unchanged. Next saves what the
// step changed; Skip saves nothing and drops that step's edits, so the
// setting keeps whatever it was. Finishing, or skipping the last step, writes
// post_upgrade_130_seen in the same request, and the wizard never shows again.
// Closing the tab part-way leaves it unseen: it comes back, with the steps
// already saved showing their new values.

type Settings = Record<string, unknown>

interface StepProps {
  settings: Settings
  /** Edits not yet saved. */
  draft: Settings
  /** The step's current value: the unsaved edit if there is one, else the stored one. */
  get: (key: string) => unknown
  set: (key: string, value: unknown) => void
  unset: (...keys: string[]) => void
  extra: { oldPasswordAccounts?: number; emailEnabled?: boolean; connectionsBaseURL?: { usable: boolean; reason: string } }
}

interface Step {
  title: string
  keys: string[]
  /** The step is part of the wizard only when this says so, for the stored settings plus the draft. */
  when?: (get: (key: string) => unknown) => boolean
  Body: (p: StepProps) => React.ReactElement
}

// ── Step 1: weekly update check ──────────────────────────────────────────────
function UpdateCheckStep({ settings, get, set }: StepProps) {
  const on = get('update_check_enabled') === true
  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        New in 1.3.0. This server can check for new releases of Go Help Desk, so that an out-of-date install does not go
        unnoticed. It does nothing unless you turn it on here.
      </p>
      <p className="text-sm text-fg-faint">{UPDATE_CHECK_DETAIL}</p>
      <p className="text-sm text-fg-soft">Currently: {settings.update_check_enabled === true ? 'on' : 'off'}.</p>
      <div className="flex items-start gap-2">
        <input
          id="wiz-update-check"
          type="checkbox"
          className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
          checked={on}
          onChange={(e) => set('update_check_enabled', e.target.checked)}
        />
        <label htmlFor="wiz-update-check" className="text-sm font-medium text-fg">
          {UPDATE_CHECK_LABEL}
        </label>
      </div>
    </div>
  )
}

// ── Step 2: staff email ──────────────────────────────────────────────────────
const STAFF_EMAIL_KEYS = [
  'staff_email_assigned_override',
  'staff_email_activity_override',
  'staff_email_group_override',
  'staff_email_sla_override',
]
const OVERRIDE_TEXT: Record<string, string> = {
  user: 'Each person chooses',
  on: 'On for everyone',
  off: 'Off for everyone',
}

function StaffEmailStep({ settings, draft, set, unset }: StepProps) {
  const stored = STAFF_EMAIL_KEYS.map((k) => (typeof settings[k] === 'string' ? (settings[k] as string) : 'user'))
  const same = stored.every((v) => v === stored[0])
  // The select shows "keep" until this step is edited, then the edited value.
  // Reading the draft rather than the stored value is the point: a stored
  // "off" must not make "Off for everyone" look already chosen.
  const choice = typeof draft[STAFF_EMAIL_KEYS[0]] === 'string' ? (draft[STAFF_EMAIL_KEYS[0]] as string) : 'keep'

  function pick(v: string) {
    if (v === 'keep') unset(...STAFF_EMAIL_KEYS)
    else for (const k of STAFF_EMAIL_KEYS) set(k, v)
  }

  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        Staff can be emailed when a ticket is assigned to them or their group, and when a requester replies on a ticket
        that is theirs. Upgrading from 1.2 turned them off, so that no staff email started without you deciding it. Email
        only has an effect once it is set up on the server.
      </p>
      <p className="text-sm text-fg-soft">
        The fourth, SLA alerts, is mail about an SLA target that has breached or is at risk of breaching. It follows the
        same choice; the SLA alerts setting under System → Email decides whether those alerts are sent at all.
      </p>
      <p className="text-sm text-fg-soft">
        Currently: {same ? OVERRIDE_TEXT[stored[0]] ?? stored[0] : 'a mix of settings'}.
      </p>
      <Select aria-label="Staff email notifications" value={choice} onChange={(e) => pick(e.target.value)}>
        <option value="keep">Leave as it is</option>
        <option value="user">Let each person choose</option>
        <option value="on">On for everyone</option>
        <option value="off">Off for everyone</option>
      </Select>
    </div>
  )
}

// ── Step 3: staff API keys ───────────────────────────────────────────────────
function ApiKeysStep({ settings, get, set }: StepProps) {
  const years = typeof settings.api_key_max_lifetime_years === 'number' ? settings.api_key_max_lifetime_years : 2
  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        New in 1.3.0: staff can create their own API keys when you allow it. A key acts as its owner and can carry only
        what that owner&rsquo;s role may do. Every new key must expire within the longest lifetime set here (2 years
        unless you change it); keys that already exist are not affected.
      </p>
      <p className="text-sm text-fg-soft">
        Currently: staff {settings.staff_can_create_api_keys === true ? 'can' : 'cannot'} create keys; new keys may live
        up to {years === -1 ? 'any length of time' : years === 1 ? '1 year' : `${years} years`}.
      </p>
      <div className="flex items-start gap-2">
        <input
          id="wiz-staff-keys"
          type="checkbox"
          className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
          checked={get('staff_can_create_api_keys') === true}
          onChange={(e) => set('staff_can_create_api_keys', e.target.checked)}
        />
        <label htmlFor="wiz-staff-keys" className="text-sm font-medium text-fg">
          Staff may create their own API keys
        </label>
      </div>
      <LifetimeSlider
        value={typeof get('api_key_max_lifetime_years') === 'number' ? (get('api_key_max_lifetime_years') as number) : undefined}
        onChange={(v) => set('api_key_max_lifetime_years', v)}
      />
    </div>
  )
}

// ── Step 4: AI assistant connections ────────────────────────────────────
// Off after an upgrade: an absent setting reads as off, and nothing here turns
// it on unless the box is ticked and Next is pressed. It cannot be ticked while
// AI assistants (MCP) is off or BASE_URL is not an address an assistant can be
// sent to; a box that is already on can always be unticked.
function ConnectionsStep({ settings, get, set, extra }: StepProps) {
  const saved = settings.mcp_connections_enabled === true
  const on = get('mcp_connections_enabled') === true
  const mcpOn = settings.mcp_enabled !== false
  const base = extra.connectionsBaseURL
  let reason = ''
  if (!mcpOn) reason = 'Turn on "AI assistants may use this help desk" under System, Authentication, AI / MCP, first: connections are made to /mcp.'
  else if (base && !base.usable) reason = `This cannot be turned on: ${base.reason || 'BASE_URL is not an address an assistant can be sent to.'}`
  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        New in 1.3.0: anyone, whatever their role, can connect an AI assistant to this help desk with their own account.
        People approve each assistant in the browser. The assistant acts as them, can only use MCP, and can be
        disconnected from their Account page. API keys are not involved.
      </p>
      <p className="text-sm text-fg-faint">
        Off by default after an upgrade; people cannot connect assistants until you turn this on.
      </p>
      <p className="text-sm text-fg-soft">Currently: {saved ? 'on' : 'off'}.</p>
      <div className="flex items-start gap-2">
        <input
          id="wiz-connections"
          type="checkbox"
          className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
          checked={on}
          disabled={!on && reason !== ''}
          aria-describedby={reason !== '' ? 'wiz-connections-reason' : undefined}
          onChange={(e) => set('mcp_connections_enabled', e.target.checked)}
        />
        <label htmlFor="wiz-connections" className="text-sm font-medium text-fg">
          Let people connect AI assistants with their own account
        </label>
      </div>
      {reason !== '' && (
        <p id="wiz-connections-reason" role="note" className="text-sm text-warning-fg">{reason}</p>
      )}
    </div>
  )
}

// ── Step 5: old-password reset window ────────────────────────────────────────
function PasswordsStep({ settings, get, set, extra }: StepProps) {
  const stored = typeof settings.password_rehash_grace_days === 'number' ? settings.password_rehash_grace_days : 30
  const days = typeof get('password_rehash_grace_days') === 'number' ? (get('password_rehash_grace_days') as number) : stored
  const n = extra.oldPasswordAccounts
  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        1.3.0 saves passwords in a stronger form. An account is upgraded the next time its owner signs in. Once the window
        below has passed since 1.3.0 first started, anyone whose password is still in the old form must reset it before
        signing in. Administrators are exempt, so the instance cannot lock itself out. The default is 30 days.
      </p>
      <p className="text-sm text-fg-soft">Currently: {stored} days.</p>
      {n !== undefined && (
        <p className="text-sm text-fg-soft">
          {n === 0
            ? 'No enabled account is still on an old password.'
            : `${n} ${n === 1 ? 'account is' : 'accounts are'} still on an old password.`}{' '}
          {n > 0 && extra.emailEnabled === true && 'Email is set up, so reset links can be emailed to them.'}
          {n > 0 && extra.emailEnabled === false &&
            'Email is not set up, so reset links cannot be emailed; an administrator would have to set their passwords from Admin, Users.'}
        </p>
      )}
      <div className="flex items-center gap-2">
        <Input
          type="number" min={1} max={365} className="w-24 text-right"
          aria-label="Days before an old password must be reset"
          value={days}
          onChange={(e) => set('password_rehash_grace_days', Math.min(365, Math.max(0, parseInt(e.target.value, 10) || 0)))}
          onBlur={() => { if (days < 1) set('password_rehash_grace_days', 1) }}
        />
        <span className="text-sm text-fg-faint">days</span>
      </div>
    </div>
  )
}

// ── Step 6: copy recipients and guests (design 3.2) ──────────────────────────
const COPY_KEYS = ['ticket_cc_enabled', 'guest_submission_enabled', 'guest_cc_enabled']

// Off after an upgrade, like the connections switch: nothing here turns it on
// unless the box is ticked and Next is pressed. Copy recipients are mailed, so
// the server refuses either switch while email is not set up, and says so.
function CopyRecipientsStep({ settings, get, set }: StepProps) {
  const on = get('ticket_cc_enabled') === true
  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        New in 1.3.0: a ticket can copy other people. Copied people are emailed each reply, and a copied person without
        an account can read and reply from a link in their email. Off by default after an upgrade.
      </p>
      <p className="text-sm text-fg-soft">
        Currently: copy recipients are {settings.ticket_cc_enabled === true ? 'on' : 'off'}.
      </p>
      <div className="flex items-start gap-2">
        <input
          id="wiz-copy-recipients"
          type="checkbox"
          className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
          checked={on}
          onChange={(e) => set('ticket_cc_enabled', e.target.checked)}
        />
        <label htmlFor="wiz-copy-recipients" className="text-sm font-medium text-fg">
          Allow copy recipients on tickets
        </label>
      </div>
      <GuestPositionGroup
        value={guestPositionOf(get)}
        onChange={(writes) => Object.entries(writes).forEach(([k, v]) => set(k, v))}
      />
      <p className="text-sm text-fg-soft">
        Uploads from copied people are a separate switch, off by default. It is not on this page: turn on Allow file
        uploads from copy recipients under System, General, Tickets, once copy recipients are on.
      </p>
    </div>
  )
}

// ── Step 7: guest file uploads (#536) ────────────────────────────────────────
const GUEST_UPLOAD_KEYS = [
  'guest_attachments_enabled',
  'guest_attachment_max_mb',
  'guest_attachment_max_per_ticket',
  'guest_attachment_uploads_per_hour',
]

// Uploads go through a guest link, so the step is only part of the wizard while
// guest links of some kind are allowed: guest submission, or copy recipients only.
// Read through the draft, so choosing that on the copy step brings it in.
const guestLinksOn = (get: (key: string) => unknown) => guestLinksAllowed(get)

function GuestUploadsStep({ settings, get, set }: StepProps) {
  const on = get('guest_attachments_enabled') === true
  const num = (key: string, fallback: number | undefined) =>
    typeof get(key) === 'number' ? (get(key) as number) : fallback
  // The per-file limit (#673) is the slider's top. Nothing about it changed on
  // upgrade, so the wizard shows the stored figure and offers no control.
  const limitMB = shownAttachmentMaxMB(settings.attachment_max_mb)
  // The guest's switch is effective only in guest submission (S8). The three
  // limits are shared with copied people's uploads, so they follow either switch.
  const submission = get('guest_submission_enabled') === true
  const guestOn = submission && on
  const copyOn = get('ticket_cc_enabled') === true && get('ticket_cc_attachments_enabled') === true
  const limitsOn = guestOn || copyOn
  return (
    <div className="space-y-3">
      <p className="text-sm text-fg-soft">
        In 1.2, a guest could upload files through the API whenever guest submission was on. 1.3.0 switches that off
        until you turn it on here. Uploads are scanned and held to the same rules as everyone else&rsquo;s, and are
        download-only. Skip this step to keep them off.
      </p>
      <p className="text-sm text-fg-soft">
        Currently: guest uploads are {settings.guest_attachments_enabled === true ? 'on' : 'off'}.
      </p>
      <div className="flex items-start gap-2">
        <input
          id="wiz-guest-uploads"
          type="checkbox"
          className="mt-0.5 h-4 w-4 shrink-0 rounded border-border-strong text-primary focus:ring-ring"
          checked={on}
          disabled={!submission}
          onChange={(e) => set('guest_attachments_enabled', e.target.checked)}
        />
        <label htmlFor="wiz-guest-uploads" className="text-sm font-medium text-fg">
          Guests may attach files
        </label>
      </div>
      {!submission && (
        <p className="text-sm text-fg-faint">
          Available with guest submission only. Uploads from copied people are switched on separately, under System,
          General, Tickets.
        </p>
      )}
      <p className="text-sm text-fg-faint">
        The largest file a guest may attach. It can never exceed the per-file limit for every upload, {limitMB} MB, set
        under System → File Attachments.
      </p>
      <GuestSizeSlider
        value={num('guest_attachment_max_mb', undefined)}
        onChange={(v) => set('guest_attachment_max_mb', v)}
        instanceMaxMB={limitMB}
        disabled={!limitsOn}
      />
      <div className="flex flex-wrap gap-x-8 gap-y-4">
        <BoundedNumberInput
          label="Most files a guest can attach to one ticket"
          hint="1 to 50. Default 5."
          min={1}
          max={50}
          value={num('guest_attachment_max_per_ticket', 5) as number}
          onChange={(v) => set('guest_attachment_max_per_ticket', v)}
          disabled={!limitsOn}
        />
        <BoundedNumberInput
          label="Guest uploads per ticket per hour"
          hint="1 to 30. Default 3."
          min={1}
          max={30}
          value={num('guest_attachment_uploads_per_hour', 3) as number}
          onChange={(v) => set('guest_attachment_uploads_per_hour', v)}
          disabled={!limitsOn}
        />
      </div>
    </div>
  )
}

// To add a step, add one entry.
const STEPS: Step[] = [
  { title: 'Weekly check for new releases', keys: ['update_check_enabled'], Body: UpdateCheckStep },
  { title: 'Staff email notifications', keys: STAFF_EMAIL_KEYS, Body: StaffEmailStep },
  { title: 'Staff API keys', keys: ['staff_can_create_api_keys', 'api_key_max_lifetime_years'], Body: ApiKeysStep },
  { title: 'AI assistant connections', keys: ['mcp_connections_enabled'], Body: ConnectionsStep },
  { title: 'Reset window for old passwords', keys: ['password_rehash_grace_days'], Body: PasswordsStep },
  { title: 'Copy recipients', keys: COPY_KEYS, Body: CopyRecipientsStep },
  { title: 'Guest file uploads', keys: GUEST_UPLOAD_KEYS, when: guestLinksOn, Body: GuestUploadsStep },
]

export function AfterUpgradePage() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [index, setIndex] = useState(0)
  const [draft, setDraft] = useState<Settings>({})
  const [error, setError] = useState('')
  const headingRef = useRef<HTMLHeadingElement>(null)

  const settingsQuery = useQuery({ queryKey: ['admin', 'settings'], queryFn: getSettings })
  const settings = settingsQuery.data
  // Neither of these is needed to answer a step; a failure just leaves its note out.
  const { data: warnings } = useQuery({ queryKey: ['security-warnings'], queryFn: getSecurityWarnings, retry: false })
  const { data: upgrade } = useQuery({ queryKey: ['admin', 'post-upgrade'], queryFn: getPostUpgrade, retry: false })
  // Whether BASE_URL can be given to an assistant (same read and key as the settings pages).
  const { data: policy } = useQuery({ queryKey: ['admin', 'settings', 'policy'], queryFn: getSettingsPolicy, staleTime: Infinity, retry: false })

  const save = useMutation({ mutationFn: (patch: Settings) => updateSettings(patch) })

  // Move focus to the step's heading, so a screen reader announces the change.
  useEffect(() => {
    headingRef.current?.focus()
  }, [index, settings])

  if (!settings) {
    if (settingsQuery.isError) {
      return <div className="p-6"><QueryError query={settingsQuery} what="the settings" /></div>
    }
    return <div className="p-6 text-sm text-fg-faint">Loading…</div>
  }

  const stepsWith = (d: Settings) =>
    STEPS.filter((s) => !s.when || s.when((key) => (key in d ? d[key] : settings[key])))
  const get = (key: string) => (key in draft ? draft[key] : settings[key])
  const steps = stepsWith(draft)
  const step = steps[index]
  const last = index === steps.length - 1
  // The one step that can drop out, and the reason, said on the final step so
  // an administrator is not left wondering where guest uploads went.
  const guestStepHidden = steps.length < STEPS.length

  const set = (key: string, value: unknown) => setDraft((d) => ({ ...d, [key]: value }))
  const unset = (...keys: string[]) =>
    setDraft((d) => Object.fromEntries(Object.entries(d).filter(([k]) => !keys.includes(k))))

  async function move(saveStep: boolean) {
    setError('')
    const patch: Settings = {}
    // Skip drops this step's edits, and an edit can be what brought the next step
    // in (the copy step does). So what is kept is asked too whether this is the end.
    const kept = saveStep ? draft : Object.fromEntries(Object.entries(draft).filter(([k]) => !step.keys.includes(k)))
    const done = last || index === stepsWith(kept).length - 1
    if (saveStep) {
      for (const k of step.keys) if (k in draft) patch[k] = draft[k]
      if ('password_rehash_grace_days' in patch && (patch.password_rehash_grace_days as number) < 1) {
        patch.password_rehash_grace_days = 1
      }
    } else {
      setDraft(kept)
    }
    if (done) patch.post_upgrade_130_seen = true

    if (Object.keys(patch).length > 0) {
      try {
        await save.mutateAsync(patch)
      } catch (err) {
        setError(extractError(err))
        return
      }
      await qc.invalidateQueries({ queryKey: ['admin', 'settings'] })
    }
    if (done) navigate({ to: '/dashboard' })
    else setIndex(index + 1)
  }

  return (
    <div className="flex min-h-dvh items-start justify-center bg-canvas p-4">
      <Card className="w-full max-w-lg">
        <CardHeader>
          <h1 className="text-xl font-semibold tracking-tight">After upgrading to 1.3.0</h1>
          <p className="mt-1 text-sm text-fg-faint">
            A few things changed. Each step shows what your install does today. Next saves a change; Skip leaves the
            setting as it is. You will not be asked again.
          </p>
        </CardHeader>
        <CardContent className="space-y-4">
          <p aria-live="polite" className="text-xs font-medium uppercase tracking-wider text-fg-faint">
            Step {index + 1} of {steps.length}
          </p>
          <h2 ref={headingRef} tabIndex={-1} className="text-lg font-semibold text-fg focus:outline-none">
            {step.title}
          </h2>
          <step.Body
            settings={settings}
            draft={draft}
            get={get}
            set={set}
            unset={unset}
            extra={{ oldPasswordAccounts: upgrade?.old_password_accounts, emailEnabled: warnings?.email?.enabled, connectionsBaseURL: policy?.connections_base_url }}
          />
          {last && guestStepHidden && (
            <p className="text-sm text-fg-faint">
              Guest file uploads stay off. They need a guest link, and guest links are off. To allow them, under
              System, Guest Access, choose Guest submission, then turn on Guests may attach files.
            </p>
          )}
          {error && <p role="alert" className="break-words text-sm text-danger-fg">{error}</p>}
          <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
            <Button type="button" variant="outline" disabled={index === 0 || save.isPending} onClick={() => { setError(''); setIndex(index - 1) }}>
              Back
            </Button>
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" disabled={save.isPending} onClick={() => move(false)}>
                Skip
              </Button>
              <Button type="button" disabled={save.isPending} onClick={() => move(true)}>
                {last ? 'Finish' : 'Next'}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
