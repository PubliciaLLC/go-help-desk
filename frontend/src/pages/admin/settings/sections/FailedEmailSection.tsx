import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { resendFailedEmail, securityWarningsQuery } from '@/api/admin'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Section } from '@/pages/admin/settings/primitives'

// The ticket and welcome mail the server gave up on. Shown only when there is some, and
// after sending, so the result stays readable once the count is back to zero.
export function FailedEmailSection() {
  const qc = useQueryClient()
  const { data } = useQuery(securityWarningsQuery)
  const [confirming, setConfirming] = useState(false)
  const send = useMutation({
    mutationFn: resendFailedEmail,
    onSuccess: () => {
      setConfirming(false)
      void qc.invalidateQueries({ queryKey: securityWarningsQuery.queryKey })
    },
  })

  const failed = data?.email?.failed_count ?? 0
  if (failed === 0 && !send.data) return null

  return (
    <Section title="Unsent email">
      <div className="space-y-3 px-5 py-4">
        {failed > 0 && (
          <>
            <p className="text-sm text-fg-muted">
              {failed === 1 ? '1 email' : `${failed} emails`} could not be sent and {failed === 1 ? 'is' : 'are'} no
              longer being retried. {failed === 1 ? 'It is' : 'They are'} kept for 30 days.
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                send.reset()
                setConfirming(true)
              }}
            >
              Send again
            </Button>
          </>
        )}
        {send.data && (
          <p role="status" className="text-sm text-fg-muted">
            {send.data.queued === 1 ? '1 email' : `${send.data.queued} emails`} queued to be sent.
          </p>
        )}
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title="Send unsent email again?"
        description="These emails may be up to 30 days old."
        confirmLabel="Send them"
        destructive={false}
        isPending={send.isPending}
        error={send.isError ? extractError(send.error) : undefined}
        onConfirm={() => send.mutate()}
      />
    </Section>
  )
}
