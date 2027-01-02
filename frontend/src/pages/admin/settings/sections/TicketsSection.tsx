import { Section } from '@/components/admin/Section'
import { SettingRow, Toggle } from '@/pages/admin/settings/primitives'
import { Input } from '@/components/ui/input'
import { BoundedNumberInput } from '@/components/admin/BoundedNumberInput'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

export function TicketsSection({ draft }: { draft: SettingsDraft }) {
  const { str, setStr, bool, setBool, num, setNum, has } = draft
  // Copy recipients (design 3.2): the master switch, the copies' upload switch
  // (S8) and four limits. Each limit reads its default when nothing is stored.
  const limit = (k: string, fallback: number) => (has(k) ? num(k) : fallback)
  return (
    <Section title="Tickets">
      <SettingRow
        label="Tracking number prefix"
        description="The GHD in GHD-2026-000001. One to eight uppercase letters or digits. Changing it affects only tickets created afterwards — numbers already issued are never rewritten, because they are in customers' inboxes and referenced in their replies. An instance that predates the rename from Open Help Desk can set this to OHD to keep one consistent series."
      >
        <Input
          value={str('ticket_prefix')}
          placeholder="GHD"
          onChange={(e) => setStr('ticket_prefix', e.target.value.toUpperCase())}
          maxLength={8}
          className="w-32 font-mono"
          aria-label="Tracking number prefix"
        />
      </SettingRow>
      {/* Absent reads off (a fresh install), here and on the server; an upgrade from 1.2 stores on (000082). (#711) */}
      <SettingRow
        label="Show Items to registered users"
        description="Show signed-in requesters the Item under each Type: an Item selector on the new-ticket page and the Item on their tickets, with the same description and custom fields staff get. Off on a new installation, and on after an upgrade from 1.2, which showed requesters the Item. While off, requesters see Category and Type only, and neither the Item nor the values of fields only an Item supplies are sent to them (not on their tickets, not in lists or filters, not over MCP), and staff assign it afterwards."
      >
        <Toggle
          label="Show Items to registered users"
          checked={bool('users_show_items')}
          onChange={(v) => setBool('users_show_items', v)}
        />
      </SettingRow>
      <SettingRow
        label="Allow copy recipients on tickets"
        description="Let people copy others on a ticket. Copied people are emailed each reply. A copied person without an account can read and reply from a link in their email. Off by default. Turning it on needs email to be set up. Where the guest position is Off, copies are paused: staff can add them, but a copy reaches no ticket and is emailed nothing. Requesters get the copy field in the other two positions (System, Guest Access)."
      >
        <Toggle
          label="Allow copy recipients on tickets"
          checked={bool('ticket_cc_enabled')}
          onChange={(v) => setBool('ticket_cc_enabled', v)}
        />
      </SettingRow>
      {bool('ticket_cc_enabled') && (
        <SettingRow
          label="Allow file uploads from copy recipients"
          description="Let a copied person upload files to the ticket, through their own link or signed in, as a requester can. Off by default. It is separate from Guests may attach files, which covers only the guest's own link: turning that on does not open uploads from copies. With it off, a copy's link still reads and replies."
        >
          <Toggle
            label="Allow file uploads from copy recipients"
            checked={bool('ticket_cc_attachments_enabled')}
            onChange={(v) => setBool('ticket_cc_attachments_enabled', v)}
          />
        </SettingRow>
      )}
      <div className="border-t px-5 py-4 flex flex-wrap gap-x-8 gap-y-4">
        <BoundedNumberInput
          label="Most copy recipients on one ticket"
          hint="1 to 25. Default 10."
          min={1}
          max={25}
          value={limit('ticket_cc_max_per_ticket', 10)}
          onChange={(v) => setNum('ticket_cc_max_per_ticket', v)}
        />
        <BoundedNumberInput
          label="Copies added per hour"
          hint="1 to 50. Default 10."
          min={1}
          max={50}
          value={limit('ticket_cc_adds_per_hour', 10)}
          onChange={(v) => setNum('ticket_cc_adds_per_hour', v)}
        />
        <BoundedNumberInput
          label="New copy recipients per address per day"
          hint="1 to 20. Default 3."
          min={1}
          max={20}
          value={limit('ticket_cc_new_per_address_per_day', 3)}
          onChange={(v) => setNum('ticket_cc_new_per_address_per_day', v)}
        />
        <BoundedNumberInput
          label="Copies guests may add per day"
          hint="4 to 1000. Default 100. The whole guest side shares it."
          min={4}
          max={1000}
          value={limit('ticket_cc_guest_adds_per_day', 100)}
          onChange={(v) => setNum('ticket_cc_guest_adds_per_day', v)}
        />
      </div>
    </Section>
  )
}
