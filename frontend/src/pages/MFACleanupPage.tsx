import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { getMe, logout, verifyMFA } from '@/api/auth'
import { extractError, extractErrorCode } from '@/api/client'
import { endUnverifiedSessions } from '@/api/endUnverified'
import { signInWithPasskey, wasCancelled } from '@/api/passkeys'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { endedLine } from '@/lib/factorChangeCopy'
import { openPasskeyEnrolAfterCode } from '@/lib/enrolNow'
import { takeReturnTo } from '@/lib/returnTo'
import { forgetCCLink } from '@/lib/ccLink'
import { useAuthStore } from '@/store/auth'

interface Props {
  /**
   * The variant shown after the person removed the passkey this session signed
   * in with (S1 case 3). Set by the page that made the removal, through the
   * route's search: `/mfa-cleanup?removedPasskey=1` (lib/mfaCleanup.ts) or `true`.
   */
  removedPasskey?: boolean
}

const PASSKEY_REQUIRED_MESSAGE =
  'Your role requires a passkey. Use a passkey to continue, or end the sessions that did not use MFA. If you no longer have your passkey, ask an administrator to remove it.'

/**
 * The route's component: reads `?removedPasskey=` from the address and hands
 * it to the page. Kept here so the router file exports only the router.
 */
export function MFACleanupRoute() {
  const { removedPasskey } = useSearch({ from: '/mfa-cleanup' })
  return <MFACleanupPage removedPasskey={removedPasskey} />
}

/**
 * The one page a restricted session may see (S1), outside the app shell. The
 * session's second step is no longer valid, so it must either prove a factor
 * the account has now (Choice 1) or end the sessions that did not use MFA
 * (Choice 2). Nothing else in the app is reachable until then.
 *
 * Which factors to offer comes from GET /me: `mfa_enabled` is the authenticator
 * app, and a passkey is on the list `reauth_methods` carries when the account
 * has one.
 *
 * Disconnecting apps needs a verified session: the Account page offers it. A
 * restricted session neither offers that nor reads the person's connections.
 */
export function MFACleanupPage({ removedPasskey = false }: Props) {
  const navigate = useNavigate()
  const user = useAuthStore((s) => s.user)
  const setUser = useAuthStore((s) => s.setUser)
  const clear = useAuthStore((s) => s.clear)

  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [verifyError, setVerifyError] = useState('')
  // Set when the server refused a code because this account's role requires a
  // passkey (S1). The code field then has no use here, so it is taken away and
  // the passkey button is the way on. Only the server's answer sets it.
  const [passkeyOnly, setPasskeyOnly] = useState(false)
  const [endError, setEndError] = useState('')
  const [endNotice, setEndNotice] = useState('')

  const hasTOTP = user?.mfa_enabled === true
  const hasPasskey = user?.reauth_methods?.includes('passkey') === true

  // Back to where the person was, or the dashboard.
  const leave = useCallback(() => {
    const back = takeReturnTo()
    if (back) navigate({ href: back })
    else navigate({ to: '/dashboard' })
  }, [navigate])

  // The page is for a restricted session only. The route is not guarded (a
  // guard would send a restricted session to itself), so the page asks /me,
  // and a healthy session (or one that was never restricted) is taken away
  // before anything here is shown: the page must not say its second step is
  // invalid when it is not.
  const [checked, setChecked] = useState(false)
  useEffect(() => {
    let live = true
    getMe()
      .then((me) => {
        if (!live) return
        setUser(me)
        if (me.mfa_cleanup_required) setChecked(true)
        else leave()
      })
      .catch(() => { if (live) navigate({ to: '/login' }) })
    return () => { live = false }
  }, [navigate, setUser, leave])

  // A proof that worked: refresh the cached user (the session is no longer
  // restricted), then go back to where the person was, or the dashboard.
  async function afterProof() {
    setUser(await getMe())
    leave()
  }

  async function verify(e: React.FormEvent) {
    e.preventDefault()
    setVerifyError('')
    setBusy(true)
    try {
      const answer = await verifyMFA(code)
      if (answer.passkey_enrollment_needed) {
        openPasskeyEnrolAfterCode()
        return
      }
      await afterProof()
    } catch (err) {
      if (extractErrorCode(err) === 'passkey_required') {
        // Our own copy, not the server's text: nothing about the account or the
        // refusal's code reaches the screen. No redirect, no retry.
        setPasskeyOnly(true)
        setVerifyError(PASSKEY_REQUIRED_MESSAGE)
      } else {
        setVerifyError(extractError(err))
      }
    } finally {
      setBusy(false)
    }
  }

  async function verifyPasskey() {
    setVerifyError('')
    setBusy(true)
    try {
      await signInWithPasskey()
      await afterProof()
    } catch (err) {
      // Dismissing the browser prompt is a choice; the person stays here.
      if (!wasCancelled(err)) setVerifyError(extractError(err))
    } finally {
      setBusy(false)
    }
  }

  async function endOthers() {
    setEndError('')
    setEndNotice('')
    setBusy(true)
    try {
      const res = await endUnverifiedSessions({})
      if (res.signed_out) {
        clear()
        navigate({ to: '/login' })
      } else {
        setEndNotice(endedLine(res.sessions_ended))
      }
    } catch (err) {
      setEndError(extractError(err))
    } finally {
      setBusy(false)
    }
  }

  async function signOut() {
    setEndError('')
    try {
      await logout()
      forgetCCLink()
      clear()
      navigate({ to: '/login' })
    } catch (err) {
      setEndError(extractError(err))
    }
  }

  if (!checked) return null

  return (
    <div className="flex min-h-screen items-center justify-center bg-canvas p-4">
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle className="text-xl wrap-anywhere">Two-step sign-in has changed for this account</CardTitle>
        </CardHeader>
        <CardContent className="space-y-6">
          <div className="space-y-2 text-sm">
            <p>This session has not used the account&apos;s second step. Verify with it to carry on, or end the sessions that did not use it.</p>
            {removedPasskey && <p>You removed the passkey this session signed in with.</p>}
          </div>

          {(hasTOTP || hasPasskey) && (
            <section aria-labelledby="cleanup-verify" className="space-y-3">
              <h2 id="cleanup-verify" className="text-base font-semibold">Verify with your current second step</h2>
              {hasTOTP && !passkeyOnly && (
                <form onSubmit={verify} className="space-y-3">
                  <div className="space-y-1">
                    <Label htmlFor="cleanup-code">Verification code</Label>
                    <Input
                      id="cleanup-code"
                      type="text"
                      inputMode="numeric"
                      maxLength={6}
                      value={code}
                      onChange={(e) => setCode(e.target.value)}
                      required
                      autoComplete="one-time-code"
                    />
                  </div>
                  <Button type="submit" className="w-full" disabled={busy}>Verify</Button>
                </form>
              )}
              {hasPasskey && (
                <Button
                  type="button"
                  variant={passkeyOnly ? 'default' : 'outline'}
                  className="w-full"
                  disabled={busy}
                  onClick={verifyPasskey}
                >
                  Use a passkey
                </Button>
              )}
              {verifyError && <p role="alert" className="text-sm text-danger-fg">{verifyError}</p>}
            </section>
          )}

          <section aria-label="End sessions" className="space-y-3">
            <Button type="button" variant="outline" className="w-full" disabled={busy} onClick={endOthers}>
              End sessions that did not use MFA
            </Button>
            <p className="text-sm text-fg-muted">This session too. You will sign in again.</p>
            {endError && <p role="alert" className="text-sm text-danger-fg">{endError}</p>}
            {endNotice && <p role="status" className="text-sm">{endNotice}</p>}
          </section>

          <div className="text-center">
            <Button type="button" variant="link" onClick={signOut}>Sign out</Button>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
