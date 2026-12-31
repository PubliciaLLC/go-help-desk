import { useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { useQueryClient } from '@tanstack/react-query'
import { disconnectAllConnections, listAllConnections } from '@/api/connections'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { ORG_CONNECTIONS_KEY } from '@/lib/connections'

// Turning "Let people connect AI assistants" off: the save that does it
// asks "Also disconnect all N connections?". Connections are kept while the
// switch is off (tokens are refused, and switching back on restores them), so
// this is the moment to end them for good.
//
// Yes ends them all (audited, no fresh proof) and then saves the switch. No saves the
// switch and ends nothing. Cancel sends nothing. If the disconnect fails nothing
// is saved, so the page is left as it was and says why.

const KEY = 'mcp_connections_enabled'

export function useConnectionsSwitchOff(draft: SettingsDraft) {
  const qc = useQueryClient()
  // total is null when it could not be counted: not knowing is not "none".
  const [ask, setAsk] = useState<{ total: number | null } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function save() {
    const goingOff = draft.stored?.[KEY] === true && !draft.bool(KEY)
    if (!goingOff) {
      draft.save()
      return
    }
    let total: number | null
    try {
      const page = await qc.fetchQuery({
        queryKey: [...ORG_CONNECTIONS_KEY, 'count'],
        queryFn: () => listAllConnections({ limit: 1 }),
        staleTime: 0,
      })
      total = page.total
    } catch {
      total = null
    }
    if (total === 0) {
      draft.save()
      return
    }
    setError('')
    setAsk({ total })
  }

  function close() {
    if (!busy) setAsk(null)
  }

  async function yes() {
    setBusy(true)
    setError('')
    try {
      await disconnectAllConnections()
    } catch (err) {
      setError(extractError(err))
      setBusy(false)
      return
    }
    setBusy(false)
    setAsk(null)
    void qc.invalidateQueries({ queryKey: ORG_CONNECTIONS_KEY })
    draft.save()
  }

  function no() {
    setAsk(null)
    draft.save()
  }

  const total = ask?.total ?? null
  const title =
    total === null ? 'Also disconnect all connections?' : total === 1 ? 'Also disconnect the 1 connection?' : `Also disconnect all ${total} connections?`
  const yesLabel = total === null ? 'Yes, disconnect all' : total === 1 ? 'Yes, disconnect it' : `Yes, disconnect all ${total}`

  const dialog = (
    <Dialog.Root open={ask !== null} onOpenChange={(open) => { if (!open) close() }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-overlay data-[state=open]:animate-in data-[state=open]:fade-in-0" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-[90vw] max-w-md -translate-x-1/2 -translate-y-1/2 rounded-lg bg-card p-5 shadow-lg focus:outline-none data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95">
          <Dialog.Title className="text-base font-semibold text-fg">{title}</Dialog.Title>
          <Dialog.Description asChild>
            <div className="mt-2 space-y-2 text-sm text-fg-muted">
              <p>
                While this is off, no assistant can use its connection, but the connections are kept, and switching it
                back on would bring them back.
              </p>
              <p>Disconnecting them ends them for good: each person has to approve an assistant again. It is recorded in the audit log with you as the actor.</p>
            </div>
          </Dialog.Description>
          {error !== '' && <p role="alert" className="mt-3 text-sm text-danger-fg">{error}</p>}
          <div className="mt-5 flex flex-wrap justify-end gap-2">
            <Button size="sm" variant="outline" disabled={busy} onClick={close}>Cancel</Button>
            <Button size="sm" variant="outline" disabled={busy} onClick={no}>No, keep them</Button>
            <Button size="sm" variant="destructive" disabled={busy} onClick={() => void yes()}>
              {busy ? 'Working…' : yesLabel}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )

  return { save, dialog }
}
