import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { clearSSOLinks, type SSOLinks } from '@/api/admin'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

const accounts = (n: number) => (n === 1 ? '1 account' : `${n} accounts`)

/**
 * The accounts still linked to an earlier identity provider, and the button that
 * clears them all. `current` is the provider in use; undefined when it is not
 * known, and then nothing is offered (the server would refuse).
 */
export function EarlierProviderLinks({ protocol, links, current }: {
  protocol: 'saml' | 'oidc'
  links: SSOLinks[] | undefined
  current: string | undefined
}) {
  const qc = useQueryClient()
  const [asking, setAsking] = useState<SSOLinks | null>(null)
  const [error, setError] = useState('')
  const [result, setResult] = useState('')
  const clear = useMutation({
    mutationFn: (provider: string) => clearSSOLinks(protocol, provider),
    onSuccess: ({ cleared, kept }) => {
      setAsking(null)
      setResult(`Links cleared: ${cleared}.` + (kept.length > 0
        ? ` Still linked, because they are administrators with no password: ${kept.join(', ')}. Give each one a password first.`
        : ''))
      qc.invalidateQueries({ queryKey: ['admin', protocol] })
      qc.invalidateQueries({ queryKey: ['admin', 'users'] })
    },
    onError: (err) => setError(extractError(err)),
  })

  const earlier = current === undefined ? [] : (links ?? []).filter((l) => l.provider !== current && l.accounts > 0)
  if (earlier.length === 0 && !result) return null
  return (
    <div className="space-y-2 rounded border border-border p-3">
      <p className="text-sm font-medium text-fg-soft">Accounts linked to an earlier identity provider</p>
      <p className="max-w-lg text-xs text-fg-faint">
        They cannot use single sign-on until their link is cleared, here or on each user&apos;s page. After that, their
        next sign-in links them by email address. Administrators are not linked that way: they sign in with their password.
      </p>
      <ul className="space-y-2">
        {earlier.map((l) => (
          <li key={l.provider} className="flex flex-wrap items-center gap-3 text-sm text-fg-soft">
            <span className="min-w-0 wrap-anywhere"><span className="font-mono text-xs">{l.provider}</span>: {accounts(l.accounts)}</span>
            <Button type="button" variant="outline" size="sm" aria-label={`Clear links to ${l.provider}`}
              onClick={() => { setError(''); setResult(''); setAsking(l) }}>
              Clear links…
            </Button>
          </li>
        ))}
      </ul>
      {result && <p role="status" className="text-sm text-success-fg">{result}</p>}
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => { if (!open && !clear.isPending) setAsking(null) }}
        title={`Clear the links to ${asking?.provider ?? ''}?`}
        description={`${accounts(asking?.accounts ?? 0)} will be unlinked, and this cannot be undone. If you mean to go back to this provider, do not clear them. Nobody is signed out. You will be asked to confirm it's you.`}
        confirmLabel="Clear links"
        isPending={clear.isPending}
        error={error}
        onConfirm={() => { if (asking) { setError(''); clear.mutate(asking.provider) } }}
      />
    </div>
  )
}

/** Offered while the form names another provider than the one people are linked to. */
export function KeepLinks({ links, current, checked, onChange }: {
  links: SSOLinks[] | undefined
  current: string
  checked: boolean
  onChange: (keep: boolean) => void
}) {
  const n = (links ?? []).find((l) => l.provider === current)?.accounts ?? 0
  if (!current || n === 0) return null
  return (
    <label className="flex max-w-lg items-start gap-2 text-sm text-fg-soft">
      <input type="checkbox" className="mt-0.5" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>
        This is the same identity provider under a new name: keep its links ({accounts(n)}). Leave this off for a
        different provider, whose people could otherwise be matched to the wrong accounts.
      </span>
    </label>
  )
}
