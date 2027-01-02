import { useId } from 'react'
import type { ConnectionView } from '@/api/types'

// The two boxes of a factor change (S1). Both start unticked: the person
// ticks what they mean, and the page resets them each time its dialog or form
// opens. The apps box is offered only to a person who holds apps, and lists them.

const SESSIONS_LABEL = 'Sign out my other sessions'
const APPS_LABEL = 'Also disconnect connected apps'

function Box({
  id,
  label,
  checked,
  onChange,
  children,
}: {
  id: string
  label: string
  checked: boolean
  onChange: (v: boolean) => void
  children?: React.ReactNode
}) {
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
        <label htmlFor={id} className="font-medium text-fg">{label}</label>
        <div id={hint} className="text-xs text-fg-faint">{children}</div>
      </div>
    </div>
  )
}

export function SessionsBox({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  const id = useId()
  return (
    <Box id={id} label={SESSIONS_LABEL} checked={checked} onChange={onChange}>
      Ends every other session, including the ones that used only a password.
    </Box>
  )
}

export function AppsBox({
  apps,
  checked,
  onChange,
}: {
  apps: ConnectionView[]
  checked: boolean
  onChange: (v: boolean) => void
}) {
  const id = useId()
  return (
    <Box id={id} label={APPS_LABEL} checked={checked} onChange={onChange}>
      <span className="block">AI assistants you allowed to act as you stop working at once, and ask you again to reconnect.</span>
      <ul className="mt-1 list-disc pl-4">
        {apps.map((c) => (
          <li key={c.id}>{c.client_name || 'Unnamed app'}</li>
        ))}
      </ul>
    </Box>
  )
}
