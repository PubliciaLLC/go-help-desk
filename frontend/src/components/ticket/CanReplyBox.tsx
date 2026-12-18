import { useId } from 'react'

// WP-22: the "Can reply" box on the staff add form (design §2.7a, T1). It is
// unticked by default. One box applies to every address in one add, and it is
// ignored for an address that has an account, which is why the help text says so.

export const CAN_REPLY_HELP =
  'People without an account can read the conversation. Tick to let them reply and attach files too. Ignored for people who have an account.'

export function CanReplyBox({
  checked,
  onChange,
}: {
  checked: boolean
  onChange: (checked: boolean) => void
}) {
  const helpId = useId()
  return (
    <div className="space-y-1">
      <label className="flex items-center gap-2 text-sm text-fg">
        <input
          type="checkbox"
          checked={checked}
          onChange={(e) => onChange(e.target.checked)}
          aria-describedby={helpId}
          className="size-4 accent-current"
        />
        Can reply
      </label>
      <p id={helpId} className="text-xs text-fg-soft">
        {CAN_REPLY_HELP}
      </p>
    </div>
  )
}
