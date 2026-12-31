import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { endUnverifiedSessions } from '@/api/endUnverified'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { AppsBox } from '@/components/FactorBoxes'
import { endedLine, factorOutcomeLines, type FactorOutcome } from '@/lib/factorChangeCopy'
import { useAuthStore } from '@/store/auth'
import { clearDismissedNotices } from '@/lib/noticeDismissal'
import { forgetReturnTo } from '@/lib/returnTo'
import { forgetCCLink } from '@/lib/ccLink'
import { MY_CONNECTIONS_KEY, useMyConnections } from '@/lib/useMyConnections'

/**
 * The end-step control: ends every session that did not use a second factor
 * the account holds now. Its own apps box, unticked, is read when the button is
 * pressed. Used on the cleanup step and in Sign out everywhere, so the
 * action stays after the step is closed.
 */
export function EndUnverifiedControl() {
  const apps = useMyConnections()
  const qc = useQueryClient()
  const clear = useAuthStore((s) => s.clear)
  const [disconnectApps, setDisconnectApps] = useState(false)
  const [ended, setEnded] = useState<number | null>(null)
  const [appsEnded, setAppsEnded] = useState(false)

  const end = useMutation({
    mutationFn: () => endUnverifiedSessions({ disconnectApps }),
    onSuccess: (res) => {
      setEnded(res.sessions_ended)
      setAppsEnded(disconnectApps && apps.list.length > 0)
      if (disconnectApps) void qc.invalidateQueries({ queryKey: MY_CONNECTIONS_KEY })
      // The session that asked was itself among those ended: the same tidy-up as signing out.
      if (res.signed_out) {
        clearDismissedNotices()
        forgetReturnTo()
        forgetCCLink()
        clear()
        window.location.href = '/login'
      }
    },
  })

  return (
    <div className="space-y-3">
      {apps.list.length > 0 && (
        <AppsBox apps={apps.list} checked={disconnectApps} onChange={setDisconnectApps} />
      )}
      <Button type="button" variant="outline" size="sm" disabled={end.isPending} onClick={() => end.mutate()}>
        {end.isPending ? 'Ending…' : 'End sessions that did not use MFA'}
      </Button>
      {end.isError && (
        <p role="alert" className="text-sm text-danger-fg">{extractError(end.error)}</p>
      )}
      {ended !== null && (
        <p role="status" className="text-sm text-success-fg">
          {endedLine(ended)}
          {appsEnded && ' Your connected apps were disconnected.'}
        </p>
      )}
    </div>
  )
}

/**
 * What a change to the second factors said: one line per outcome. The sessions
 * that did not use the new factor are already ended by then, so there is no
 * end step here; Sign out everywhere keeps its own control.
 */
export function FactorChangeNotice({ outcome }: { outcome: FactorOutcome }) {
  const lines = factorOutcomeLines(outcome)
  return (
    <>
      {lines.map((line) => (
        <p key={line} role="status" className="mt-3 text-sm text-success-fg">{line}</p>
      ))}
    </>
  )
}
