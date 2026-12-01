import { Button } from '@/components/ui/button'
import { accessWords, lastUsedWords, returnsWords } from '@/lib/connections'
import type { ConnectionView } from '@/api/types'

/**
 * One connection in a list (H6): the app's name, where it returns, what it may
 * do, and its dates, with a Disconnect button. Shared by the person's own list
 * and the administrator's card.
 *
 * Everything here that came from an app (its name, its host, its software id)
 * is text. The name is isolated with <bdi> so that one written right to left
 * cannot reorder the words around it.
 */
export function ConnectionRow({ c, onDisconnect, extra }: {
  c: ConnectionView
  onDisconnect: () => void
  /** More under the dates: the administrator's software id and audit link. */
  extra?: React.ReactNode
}) {
  const name = c.client_name.trim()
  return (
    <li className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2 py-3">
      <div className="min-w-0 flex-1 basis-56">
        <p className="text-sm font-medium text-fg wrap-anywhere">
          {name !== '' ? <bdi>{name}</bdi> : 'An app that did not give a name'}
        </p>
        <p className="mt-0.5 text-sm text-fg-muted wrap-anywhere">
          Returns to <bdi>{returnsWords(c.redirect)}</bdi> · {accessWords(c.scopes)}
        </p>
        <p className="mt-0.5 text-xs text-fg-faint">
          Connected {new Date(c.created_at).toLocaleDateString()} · Last used {lastUsedWords(c.last_used_at)} · Expires{' '}
          {new Date(c.expires_at).toLocaleDateString()}
        </p>
        {extra}
      </div>
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
        aria-label={`Disconnect ${name !== '' ? name : 'this app'}`}
        onClick={onDisconnect}
      >
        Disconnect
      </Button>
    </li>
  )
}
