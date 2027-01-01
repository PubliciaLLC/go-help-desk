import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { healthState } from '@/lib/maintenance'

// "Maintenance in progress" (#873): what an open tab shows while the server
// waits for `server rotate-secrets`. The same words as the server's own page,
// and no branding, no link to sign in and nothing from the database.
//
// It asks /health every 15 seconds, then 30, then 60 while it is still down,
// and reloads the page once the server says ok. The reload is what brings the
// app back: the old cookie no longer opens under the new key, so the first API
// call sends the person to sign in, once.

const FIRST_WAIT_MS = 15_000
const LONGEST_WAIT_MS = 60_000

export function MaintenanceScreen() {
  const heading = useRef<HTMLHeadingElement>(null)
  const [note, setNote] = useState('')

  useEffect(() => {
    heading.current?.focus()
  }, [])

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    let delay = FIRST_WAIT_MS
    let stopped = false

    const check = async () => {
      const state = await healthState()
      if (stopped) return
      if (state === 'ok') {
        window.location.reload()
        return
      }
      // Still down: the next check is twice as far off, up to the longest wait.
      // Only a server that says maintenance is announced, and only the first time,
      // to spare screen readers; an unreachable server is not "still in maintenance".
      delay = Math.min(delay * 2, LONGEST_WAIT_MS)
      if (state === 'maintenance') {
        setNote((n) => n || `Still in maintenance. Checking again in ${delay / 1000} seconds.`)
      }
      timer = setTimeout(check, delay)
    }

    timer = setTimeout(check, FIRST_WAIT_MS)
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [])

  return (
    <div className="flex min-h-dvh items-center justify-center bg-canvas p-4">
      <main className="max-w-md space-y-4">
        <h1 ref={heading} tabIndex={-1} className="text-2xl font-semibold text-fg outline-none">
          Maintenance in progress
        </h1>
        <p className="text-fg-muted">
          This help desk is being updated and will be back shortly. You do not need to do anything.
          This page reloads by itself when the help desk is ready. You may need to sign in again.
        </p>
        <p role="status" aria-live="polite" className="sr-only">{note}</p>
        <Button onClick={() => window.location.reload()}>Check again</Button>
      </main>
    </div>
  )
}
