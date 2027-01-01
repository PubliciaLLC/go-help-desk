import { useEffect } from 'react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { healthState, holdsToken, maintenance } from '@/lib/maintenance'

// What the router shows when a page's guard, its code or its render failed. A
// reload, not a retry in place: after an upgrade the page's own file can be gone
// from the server, and only a reload fetches the new list of files.
export function RouteError() {
  // #873: a page that failed to load during maintenance (its lazy chunk answered
  // the maintenance page) shows the maintenance state, not this error.
  useEffect(() => {
    if (holdsToken()) return
    void healthState().then((state) => { if (state === 'maintenance') maintenance.enter() })
  }, [])
  return (
    <div className="flex min-h-dvh items-center justify-center bg-canvas p-4">
      <Card className="w-full max-w-sm">
        <CardHeader><CardTitle className="text-xl">This page could not be loaded</CardTitle></CardHeader>
        <CardContent className="space-y-4">
          <p role="alert" className="text-sm text-fg-muted">
            The server may be restarting, or your connection may have dropped. Try again in a moment.
          </p>
          <Button onClick={() => window.location.reload()}>Reload the page</Button>
        </CardContent>
      </Card>
    </div>
  )
}
