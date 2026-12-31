import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'

import { addGuestCC, removeGuestCC, type GuestCopy } from '@/api/guest'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

// The people in copy on a guest's ticket, for the guest's own link: every
// address, Remove for the ones the server says the guest may take off, and one
// box to add another. Every rule (limits, blocked domains, a closed ticket) is
// the server's; this shows its answer.
export function GuestCopies({ token, copies, closed }: { token: string; copies: GuestCopy[]; closed: boolean }) {
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const refresh = () => qc.invalidateQueries({ queryKey: ['guest-ccs', token] })

  const add = useMutation({
    mutationFn: () => addGuestCC(token, [email.trim()]),
    onSuccess: () => {
      setEmail('')
      return refresh()
    },
  })
  const remove = useMutation({ mutationFn: (id: string) => removeGuestCC(token, id), onSuccess: refresh })
  const failed = add.error ?? remove.error

  // Nothing to show and nothing to do.
  if (closed && copies.length === 0) return null

  return (
    <section aria-labelledby="guest-copies" className="space-y-2 border-t pt-4 text-sm">
      <h2 id="guest-copies" className="font-medium text-fg">People in copy</h2>
      <p className="text-fg-muted">They get this ticket&apos;s updates by email and can open it.</p>
      {copies.length > 0 && (
        <ul className="space-y-1">
          {copies.map((c) => (
            <li key={c.id} className="flex items-center justify-between gap-3">
              <span className="wrap-anywhere">{c.email}</span>
              {c.removable && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  aria-label={`Remove ${c.email}`}
                  disabled={remove.isPending}
                  onClick={() => { add.reset(); remove.mutate(c.id) }}
                >
                  Remove
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {!closed && (
        <form
          className="space-y-1"
          onSubmit={(e) => {
            e.preventDefault()
            remove.reset()
            if (email.trim()) add.mutate()
          }}
        >
          <Label htmlFor="guest-copy-email">Email address to add</Label>
          <div className="flex gap-2">
            <Input id="guest-copy-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
            <Button type="submit" variant="outline" disabled={!email.trim() || add.isPending}>
              {add.isPending ? 'Adding…' : 'Add'}
            </Button>
          </div>
        </form>
      )}
      {failed && <p role="alert" className="text-danger-fg wrap-anywhere">{extractError(failed)}</p>}
    </section>
  )
}
