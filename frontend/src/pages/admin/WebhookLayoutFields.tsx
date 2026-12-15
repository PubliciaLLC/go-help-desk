import { useQuery } from '@tanstack/react-query'
import { getWebhookMessageFields } from '@/api/admin'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import type { WebhookMessageField, WebhookMessageFields, WebhookMessageLayout, WebhookMessageLayouts } from '@/api/types'

// A chat format is one a layout applies to (#697). Raw stays ids only and Jira
// keeps its fixed keys, so neither has a layout to edit.
export type ChatFormat = 'slack' | 'teams' | 'discord'

// The lines the editor shows: the ticked ones in their saved order, then the
// rest the event offers. Only the ticked ones are saved, so there is no order
// to keep for a line that is not on the message.
function rowsOf(layout: WebhookMessageLayout, offered: WebhookMessageField[]) {
  return [
    ...layout.lines.map((key) => ({ key, ticked: true })),
    ...offered.filter((k) => !layout.lines.includes(k)).map((key) => ({ key, ticked: false })),
  ]
}

function LayoutEditor({
  event,
  layout,
  offered,
  labels,
  onChange,
}: {
  event: string
  layout: WebhookMessageLayout
  offered: WebhookMessageField[]
  labels: Map<string, string>
  onChange: (l: WebhookMessageLayout) => void
}) {
  const rows = rowsOf(layout, offered)
  const lines = layout.lines

  function move(i: number, by: -1 | 1) {
    const next = [...lines]
    ;[next[i], next[i + by]] = [next[i + by], next[i]]
    onChange({ ...layout, lines: next })
  }
  function toggle(key: WebhookMessageField, on: boolean) {
    onChange({ ...layout, lines: on ? [...lines, key] : lines.filter((k) => k !== key) })
  }

  return (
    <div role="group" aria-label={`Layout for ${event}`} className="mt-2 space-y-2 rounded border bg-card p-3">
      <label className="flex min-h-[24px] items-center gap-2 text-sm text-fg">
        <input
          type="checkbox"
          checked={layout.subject}
          onChange={(e) => onChange({ ...layout, subject: e.target.checked })}
        />
        <span>Subject on the first line</span>
      </label>
      <ul className="space-y-1">
        {rows.map(({ key, ticked }) => {
          const label = labels.get(key) ?? key
          const i = lines.indexOf(key)
          return (
            <li key={key} className="flex items-center gap-2">
              <label className="flex min-h-[24px] min-w-0 flex-1 items-center gap-2 text-sm text-fg-soft">
                <input type="checkbox" checked={ticked} onChange={(e) => toggle(key, e.target.checked)} />
                <span className="min-w-0 wrap-anywhere">{label}</span>
              </label>
              <Button
                type="button"
                size="sm"
                variant="outline"
                aria-label={`Move up ${label}`}
                disabled={!ticked || i === 0}
                onClick={() => move(i, -1)}
              >
                Move up
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                aria-label={`Move down ${label}`}
                disabled={!ticked || i === lines.length - 1}
                onClick={() => move(i, 1)}
              >
                Move down
              </Button>
            </li>
          )
        })}
      </ul>
      <p className="text-xs text-fg-faint">
        Every message starts with the tracking number and what happened, and ends with a link to the ticket.
      </p>
    </div>
  )
}

// The Message layout fieldset (#697): one row for each event the hook gets,
// Default until customised. Customise starts from the format's default, which
// the server supplies, so the page keeps no second copy of it. A custom row
// shows its editor; Reset removes the event's key, which is the default again.
export function WebhookLayoutFields({
  format,
  events,
  layouts,
  onChange,
}: {
  format: ChatFormat
  events: string[]
  layouts: WebhookMessageLayouts
  onChange: (l: WebhookMessageLayouts) => void
}) {
  const { data, isLoading } = useQuery<WebhookMessageFields>({
    queryKey: ['admin', 'webhook-message-fields'],
    queryFn: getWebhookMessageFields,
    staleTime: Infinity,
  })

  const catalogue = data?.events
  const labels = new Map((data?.fields ?? []).map((f) => [f.key as string, f.label]))
  const shown = catalogue ? events.filter((e) => catalogue[e] !== undefined) : []

  function set(event: string, layout: WebhookMessageLayout | undefined) {
    const next = { ...layouts }
    if (layout) next[event] = layout
    else delete next[event]
    onChange(next)
  }

  return (
    <fieldset className="space-y-2">
      <legend className="text-xs font-medium text-fg-soft">Message layout</legend>
      <p className="text-xs text-fg-faint">
        Choose which lines each event&apos;s message carries, and in what order. An event left as Default
        sends the message it always has.
      </p>
      {isLoading ? (
        <Spinner />
      ) : !catalogue ? (
        <p className="text-sm text-fg-faint">The message fields could not be loaded.</p>
      ) : (
        <ul className="space-y-2">
          {shown.map((e) => {
            const custom = layouts[e]
            return (
              <li key={e}>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs text-fg">{e}</span>
                  <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-fg-soft">{custom ? 'Custom' : 'Default'}</span>
                  {custom ? (
                    <Button type="button" size="sm" variant="outline" aria-label={`Reset to default ${e}`} onClick={() => set(e, undefined)}>
                      Reset to default
                    </Button>
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      aria-label={`Customise ${e}`}
                      onClick={() => {
                        const d = catalogue[e].defaults[format]
                        set(e, { subject: d.subject, lines: [...d.lines] })
                      }}
                    >
                      Customise
                    </Button>
                  )}
                </div>
                {custom && (
                  <LayoutEditor
                    event={e}
                    layout={custom}
                    offered={catalogue[e].offered}
                    labels={labels}
                    onChange={(l) => set(e, l)}
                  />
                )}
              </li>
            )
          })}
        </ul>
      )}
    </fieldset>
  )
}
