import { useId, useState, useSyncExternalStore } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { useQuery } from '@tanstack/react-query'
import { getMe, reauthWithPassword, verifyMFA } from '@/api/auth'
import { extractError } from '@/api/client'
import { signInWithPasskey, wasCancelled } from '@/api/passkeys'
import type { ReauthMethod, User } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { reauth } from '@/lib/reauth'
import { storeReturnTo } from '@/lib/returnTo'

// "Confirm it's you" (H1/H2 step-up), mounted once at the app root.
//
// The API client opens it when the server answers 403 `reauth_required` (see
// lib/reauth.ts); it offers the ways this account has, in the order GET /me
// lists them, and answers the waiting requests. It never decides what is
// allowed: the list is the server's.

const SSO_NAMES = { oidc: 'OIDC', saml: 'SAML' } as const

function useOpen() {
  return useSyncExternalStore(reauth.subscribe, reauth.isOpen)
}

export function ReauthDialog() {
  const open = useOpen()
  return (
    <Dialog.Root open={open} onOpenChange={(next) => { if (!next) reauth.settle(false) }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-[60] bg-overlay data-[state=open]:animate-in data-[state=open]:fade-in-0" />
        <Dialog.Content
          className="fixed left-1/2 top-1/2 z-[70] max-h-[90vh] w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-lg bg-card p-5 shadow-lg focus:outline-none"
        >
          <Body />
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

// Mounted only while the dialog is open, so the account is read afresh each
// time: the session id has changed since the last proof, and so may what the
// account can prove with.
function Body() {
  const me = useQuery<User>({ queryKey: ['reauth', 'me'], queryFn: getMe, staleTime: 0, gcTime: 0, retry: false })
  const methods: ReauthMethod[] = me.data?.reauth_methods ?? []
  const sso = me.data?.reauth_sso
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  // Runs one way of proving it. A failure stays in the dialog; success answers
  // every request that was refused.
  async function prove(run: () => Promise<void>) {
    setError('')
    setBusy(true)
    try {
      await run()
    } catch (err) {
      // Dismissing the browser's passkey prompt is a choice, not a failure.
      if (!wasCancelled(err)) setError(extractError(err))
      setBusy(false)
      return
    }
    setBusy(false)
    reauth.settle(true)
  }

  // "Sign in again with <provider>". Which provider is the server's to say
  // (`reauth_sso`); with none named there is nothing to offer, because the
  // wrong provider would sign in, or adopt, a different account.
  function signInAgain() {
    if (!sso) return
    storeReturnTo(window.location.pathname + window.location.search)
    window.location.assign(`/api/v1/auth/${sso}/login?reauth=1`)
  }

  const offered = methods.filter((m) => m !== 'sso' || sso)

  return (
    <>
      <Dialog.Title className="text-base font-semibold text-fg">Confirm it&apos;s you</Dialog.Title>
      <Dialog.Description className="mt-2 text-sm text-fg-muted">
        This change needs you to prove who you are again. It&apos;s been more than 15 minutes since you last did.
      </Dialog.Description>

      {me.isPending && <div className="flex justify-center py-6"><Spinner /></div>}
      {me.isError && <p role="alert" className="mt-3 text-sm text-danger-fg">{extractError(me.error)}</p>}

      {me.isSuccess && offered.length === 0 && (
        <p className="mt-3 text-sm text-fg-muted">
          You can&apos;t confirm it&apos;s you from here. Ask another administrator, or have the server&apos;s operator run
          {' '}<code className="font-mono">server unlock</code> for your account.
        </p>
      )}

      {offered.map((method, i) => (
        <div key={method} className={i === 0 ? 'mt-4' : 'mt-4 border-t pt-4'}>
          {method === 'password' && <PasswordForm first={i === 0} busy={busy} onSubmit={(pw) => prove(() => reauthWithPassword(pw))} />}
          {method === 'totp' && <CodeForm first={i === 0} busy={busy} onSubmit={(code) => prove(() => verifyMFA(code))} />}
          {method === 'passkey' && (
            <Button type="button" autoFocus={i === 0} variant={i === 0 ? 'default' : 'outline'} disabled={busy} onClick={() => void prove(signInWithPasskey)}>
              Use a passkey
            </Button>
          )}
          {method === 'sso' && sso && (
            <Button type="button" autoFocus={i === 0} variant={i === 0 ? 'default' : 'outline'} disabled={busy} onClick={signInAgain}>
              Sign in again with {SSO_NAMES[sso]}
            </Button>
          )}
        </div>
      ))}

      {error && <p role="alert" className="mt-3 text-sm text-danger-fg">{error}</p>}

      <div className="mt-5 flex justify-end">
        <Button size="sm" variant="outline" onClick={() => reauth.settle(false)}>Cancel</Button>
      </div>
    </>
  )
}

function PasswordForm({ first, busy, onSubmit }: { first: boolean; busy: boolean; onSubmit: (password: string) => void }) {
  const [password, setPassword] = useState('')
  const id = useId()
  return (
    <form className="space-y-2" onSubmit={(e) => { e.preventDefault(); onSubmit(password) }}>
      <Label htmlFor={id}>Password</Label>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          id={id}
          type="password"
          autoComplete="current-password"
          autoFocus={first}
          className="min-w-0 flex-1"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
        <Button type="submit" disabled={busy}>{busy ? 'Checking…' : 'Confirm'}</Button>
      </div>
    </form>
  )
}

function CodeForm({ first, busy, onSubmit }: { first: boolean; busy: boolean; onSubmit: (code: string) => void }) {
  const [code, setCode] = useState('')
  const id = useId()
  return (
    <form className="space-y-2" onSubmit={(e) => { e.preventDefault(); onSubmit(code) }}>
      <Label htmlFor={id}>Code from your authenticator app</Label>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          id={id}
          inputMode="numeric"
          maxLength={6}
          autoComplete="one-time-code"
          autoFocus={first}
          className="min-w-0 flex-1"
          value={code}
          onChange={(e) => setCode(e.target.value)}
          required
        />
        <Button type="submit" disabled={busy}>{busy ? 'Checking…' : 'Verify'}</Button>
      </div>
    </form>
  )
}
