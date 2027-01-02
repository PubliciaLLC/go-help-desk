import { Section } from '@/components/admin/Section'
import { SettingRow, Toggle } from '@/pages/admin/settings/primitives'
import { EmailStatusNote } from '@/pages/admin/settings/primitives'
import { GuestSizeSlider } from '@/components/admin/GuestSizeSlider'
import { BoundedNumberInput } from '@/components/admin/BoundedNumberInput'
import { attachmentLimits } from '@/pages/admin/settings/sections/attachmentLimits'
import { GuestPositionGroup } from '@/pages/admin/settings/GuestPositionGroup'
import { guestLinksAllowed, guestPositionOf } from '@/pages/admin/settings/guestPosition'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

export function SubmissionsSection({ draft }: { draft: SettingsDraft }) {
  const { bool, setBool, num, setNum, has } = draft
  const { overallMB, guestValue } = attachmentLimits(draft)
  // The public form and its choices need submission. The guest's own upload
  // switch is effective only in Guest submission (S8); a copy's upload switch only
  // while copy recipients are on. The three limits are shared by both links, so
  // they are enabled while either upload is effective.
  const submissionOff = !bool('guest_submission_enabled')
  const linksOff = !guestLinksAllowed((k) => bool(k))
  const guestUploadsOn = !submissionOff && bool('guest_attachments_enabled')
  const copyUploadsOn = bool('ticket_cc_enabled') && bool('ticket_cc_attachments_enabled')
  const limitsOn = guestUploadsOn || copyUploadsOn
  const typesOff = !bool('guests_show_types')
  const itemsWhy = submissionOff
    ? 'Unavailable while guest submission is off.'
    : typesOff
      ? 'Unavailable while Show Types to guests is off.'
      : undefined
  return (
    <Section title="Submissions">
      <div className="px-5 py-4">
        <GuestPositionGroup
          value={guestPositionOf((k) => bool(k))}
          onChange={(writes) => Object.entries(writes).forEach(([k, v]) => setBool(k, v))}
        />
      </div>
      <EmailStatusNote on={!linksOff} />
      {/* Dependent on guest links (#445): shown under the guest choice, unavailable
          while no guest link is allowed, and the server ignores it in that state too. */}
      <SettingRow
        label="Guests may attach files"
        description="Let a guest add files to their ticket from the link they were emailed. Off by default. It only takes effect in the Guest submission position. Uploads from copied people have their own switch, under System, General, Tickets. Uploads are scanned and held to the same rules as everyone else's, and are download-only."
      >
        <Toggle
          label="Guests may attach files"
          checked={bool('guest_attachments_enabled')}
          disabled={submissionOff}
          describedBy={submissionOff ? 'guests-attach-files-why' : undefined}
          onChange={(v) => setBool('guest_attachments_enabled', v)}
        />
      </SettingRow>
      {submissionOff && (
        <p id="guests-attach-files-why" className="px-5 pb-3 text-xs text-fg-faint">
          Unavailable outside the guest submission position. Uploads from copied people are switched on separately, under System, General, Tickets.
        </p>
      )}
      {/* Dependent on guest submission, like the row above, and Items on Types
          (#711): the server computes the effective values, so the stored ones
          are kept while a toggle is unavailable. */}
      <SettingRow
        label="Show Types to guests"
        description="Show guests a Type selector under Category on the guest form, with the same descriptions. Off on a new installation, and on after an upgrade from 1.2, whose API served every type to anyone. While off, guests choose a Category only. It only takes effect while guest submission is on, and it makes the names and descriptions of every active type public to anyone who can open the form."
      >
        <Toggle
          label="Show Types to guests"
          checked={bool('guests_show_types')}
          disabled={submissionOff}
          describedBy={submissionOff ? 'guests-show-types-why' : undefined}
          onChange={(v) => setBool('guests_show_types', v)}
        />
      </SettingRow>
      {submissionOff && (
        <p id="guests-show-types-why" className="px-5 pb-3 text-xs text-fg-faint">Unavailable while guest submission is off.</p>
      )}
      <SettingRow
        label="Show Items to guests"
        description="Show guests an Item selector under Type on the guest form. Off on a new installation, and on after an upgrade from 1.2. Needs guest submission on and Show Types to guests, and makes the names and descriptions of every active item public too. This is separate from Show Items to registered users: with this on and that off, a registered user can sign out and read the item list."
      >
        <Toggle
          label="Show Items to guests"
          checked={bool('guests_show_items')}
          disabled={Boolean(itemsWhy)}
          describedBy={itemsWhy ? 'guests-show-items-why' : undefined}
          onChange={(v) => setBool('guests_show_items', v)}
        />
      </SettingRow>
      {itemsWhy && <p id="guests-show-items-why" className="px-5 pb-3 text-xs text-fg-faint">{itemsWhy}</p>}
      <div className="border-t px-5 py-4 space-y-2">
        <div className="text-sm text-fg-faint">
          The largest file a guest may attach. It can never exceed the per-file limit for every upload, {overallMB} MB, set under System → File Attachments.
        </div>
        <GuestSizeSlider
          value={guestValue}
          onChange={(v) => setNum('guest_attachment_max_mb', v)}
          instanceMaxMB={overallMB}
          disabled={!limitsOn}
        />
        {!limitsOn && (
          <p className="text-xs text-fg-faint">Unavailable while no upload switch is on.</p>
        )}
      </div>
      <div className="border-t px-5 py-4 space-y-4">
        <div className="text-sm text-fg-faint">
          How much one guest can put on a ticket. The cap counts only files guests attached; staff files do not count
          toward it. The hourly figure is per ticket: a guest and the people copied on the ticket share it. These limits also
          apply to files a copy recipient uploads through its link.
        </div>
        <div className="flex flex-wrap gap-8">
          <BoundedNumberInput
            label="Most files a guest can attach to one ticket"
            hint="1 to 50. Default 5."
            min={1}
            max={50}
            value={has('guest_attachment_max_per_ticket') ? num('guest_attachment_max_per_ticket') : 5}
            onChange={(v) => setNum('guest_attachment_max_per_ticket', v)}
            disabled={!limitsOn}
          />
          <BoundedNumberInput
            label="Guest uploads per ticket per hour"
            hint="1 to 30. Default 3."
            min={1}
            max={30}
            value={has('guest_attachment_uploads_per_hour') ? num('guest_attachment_uploads_per_hour') : 3}
            onChange={(v) => setNum('guest_attachment_uploads_per_hour', v)}
            disabled={!limitsOn}
          />
        </div>
      </div>
    </Section>
  )
}
