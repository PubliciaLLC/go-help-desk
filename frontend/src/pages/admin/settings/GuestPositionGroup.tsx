import { useId } from 'react'
import { guestPositionWrites, type GuestPosition } from '@/pages/admin/settings/guestPosition'

// The guest radio group: Off, Copy recipients only, Guest submission. Native
// radios, so the arrow keys move the choice and only the checked one is in the
// tab order. Each choice says what it allows, tied to its radio.
const OPTIONS: Array<{ value: GuestPosition; label: string; description: string }> = [
  {
    value: 'off',
    label: 'Off',
    description:
      'Only people with an account can file tickets. Copies are paused: staff can still add them, but a copy reaches no ticket and is emailed nothing. A requester can copy people in Copy recipients only or Guest submission.',
  },
  {
    value: 'cc',
    label: 'Copy recipients only',
    description:
      'People without an account can be copied on tickets and use the link they are emailed to read and reply. To attach files, a copied person needs Allow file uploads from copy recipients, under Tickets, which is off by default. The public guest form stays off.',
  },
  {
    value: 'submission',
    label: 'Guest submission',
    description:
      'Anyone can file a ticket with the public form and follow it by email link. Includes copy recipients.',
  },
]

export function GuestPositionGroup({ value, onChange }: { value: GuestPosition; onChange: (writes: Record<string, boolean>) => void }) {
  const name = useId()
  return (
    <fieldset className="space-y-3">
      <legend className="text-sm font-medium text-fg">Guests (people without an account)</legend>
      {OPTIONS.map((o) => {
        const id = `${name}-${o.value}`
        const descId = `${id}-desc`
        return (
          <div key={o.value} className="flex items-start gap-2">
            <input
              id={id}
              type="radio"
              name={name}
              value={o.value}
              checked={value === o.value}
              aria-describedby={descId}
              onChange={() => onChange(guestPositionWrites(o.value))}
              className="mt-0.5 h-4 w-4 shrink-0 border-border-strong text-primary focus:ring-ring"
            />
            <div className="min-w-0">
              <label htmlFor={id} className="text-sm font-medium text-fg">{o.label}</label>
              <p id={descId} className="text-sm text-fg-faint">{o.description}</p>
            </div>
          </div>
        )
      })}
    </fieldset>
  )
}
