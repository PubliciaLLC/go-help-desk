import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import type { FactorOutcome } from './factorChangeCopy'
import { MY_CONNECTIONS_KEY } from './useMyConnections'

/**
 * What the last change to the account's second factors did, for the lines
 * shown after it. Showing an outcome that ended connected apps reads the list
 * again, so the Connected apps section is right without a reload.
 */
export function useFactorChangeNotice() {
  const qc = useQueryClient()
  const [outcome, setOutcome] = useState<FactorOutcome | null>(null)
  return {
    outcome,
    show(o: FactorOutcome) {
      setOutcome(o)
      if (o.appsEnded) void qc.invalidateQueries({ queryKey: MY_CONNECTIONS_KEY })
    },
  }
}
