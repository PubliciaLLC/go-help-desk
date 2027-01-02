import { useEffect, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { verifyEmail, lookupVerification, getMe } from '@/api/auth'
import { useAuthStore } from '@/store/auth'
import { extractError, extractErrorCode } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { MFAEnrollForm } from '@/components/MFAEnrollForm'
import { PasskeyEnrollForm } from '@/components/PasskeyEnrollForm'
import { useUrlToken } from '@/hooks/useUrlToken'

// The display name and password are chosen here, not on the signup form
// (#360, #374): only whoever reads the inbox reaches this page, so only they
// choose them. Neither is pre-filled; a pre-filled value could only have come
// from a signup, which anyone can send.
export function VerifyEmailPage() {
  const navigate = useNavigate()
  const { setUser } = useAuthStore()
  const token = useUrlToken()
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState(token ? '' : 'No verification token found in the URL.')
  // A link that cannot work replaces the form; a refused name or password, or
  // a fault, keeps it, because the link may still be good.
  const [linkDead, setLinkDead] = useState(!token)
  const [loading, setLoading] = useState(false)
  // The server is not taking this signup (signup off, "Require SAML", or the
  // address's domain no longer allowed). The link is not spent, so this is neither a dead link nor a fault: say why and stop.
  const [refused, setRefused] = useState('')
  const [account, setAccount] = useState<{ email: string } | null>(null)
  // The verified session owes MFA enrolment (#369); nothing else will answer
  // it until that is done.
  const [mustEnrol, setMustEnrol] = useState(false)
  // Or a passkey, for a role that must use one (#616).
  const [mustEnrolPasskey, setMustEnrolPasskey] = useState(false)

  // Look the link up first (#370): to show which address this is, to hand a
  // password manager the address, and to say a dead link is dead before a
  // password is typed. Only a verdict on the link (token_invalid or
  // token_expired) closes the form, here and on submit; a network error or a
  // server fault leaves it (#373).
  useEffect(() => {
    if (!token) return
    lookupVerification(token)
      .then(setAccount)
      .catch((err) => {
        const code = extractErrorCode(err)
        if (code === 'token_expired' || code === 'token_invalid') refuseLink(code)
        if (code === 'signup_disabled' || code === 'domain_not_allowed') setRefused(extractError(err))
      })
  }, [token])

  function refuseLink(code: string) {
    setLinkDead(true)
    setError(
      code === 'token_expired'
        ? 'This verification link has expired. Please sign up again to receive a new one.'
        : 'This verification link is invalid or has already been used.',
    )
  }

  async function finishSignIn() {
    setUser(await getMe())
    navigate({ to: '/dashboard' })
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    if (password !== confirm) {
      setError('Passwords do not match.')
      return
    }
    setLoading(true)
    try {
      const { user, mfa_enrollment_needed, passkey_enrollment_needed } = await verifyEmail(token, displayName, password)
      if (mfa_enrollment_needed) {
        setMustEnrol(true)
      } else if (passkey_enrollment_needed) {
        setMustEnrolPasskey(true)
      } else {
        setUser(user)
        navigate({ to: '/dashboard' })
      }
    } catch (err) {
      // The code, not the message. Comparing the message to a code meant
      // the expired branch never fired: an expired link was always reported
      // as invalid or already used, and the advice to sign up again — the one
      // thing that would have helped — was unreachable.
      const code = extractErrorCode(err)
      if (code === 'token_expired' || code === 'token_invalid') {
        refuseLink(code)
      } else if (code === 'signup_disabled' || code === 'domain_not_allowed') {
        setRefused(extractError(err))
      } else if (code === 'password_too_short' || code === 'password_too_long' || code === 'display_name_required') {
        setError(extractError(err))
      } else {
        // Not a verdict on the link: a network error or a server fault (#373).
        // The link may still be good, so the form stays.
        setError('Something went wrong. Please try again.')
      }
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-canvas">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle className="text-xl">
            {mustEnrolPasskey ? 'Register a passkey'
              : mustEnrol ? 'Set up two-factor authentication'
              : 'Finish creating your account'}
          </CardTitle>
        </CardHeader>
        <CardContent>
          {mustEnrolPasskey ? (
            <PasskeyEnrollForm onEnrolled={finishSignIn} />
          ) : mustEnrol ? (
            <MFAEnrollForm onEnrolled={finishSignIn} />
          ) : refused ? (
            <div className="space-y-3 text-sm text-fg-soft">
              <p role="alert" className="text-danger-fg">{refused}</p>
              <p>
                <Link to="/login" className="text-link hover:underline">
                  Back to sign in
                </Link>
              </p>
            </div>
          ) : linkDead ? (
            <div className="space-y-3 text-sm text-fg-soft">
              <p role="alert" className="text-danger-fg">{error}</p>
              <p>
                <Link to="/signup" className="text-link hover:underline">
                  Back to sign up
                </Link>
              </p>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="space-y-4">
              {/* The address only: it is all the lookup returns. The name is
                  chosen below; none is stored before verification (#374). */}
              {account && (
                <div className="space-y-1">
                  <Label htmlFor="email">Email</Label>
                  <Input id="email" type="email" value={account.email} readOnly autoComplete="username" />
                </div>
              )}
              <div className="space-y-1">
                <Label htmlFor="display_name">Display name</Label>
                <Input
                  id="display_name"
                  type="text"
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                  required
                  autoComplete="name"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="password">Password</Label>
                <Input
                  id="password"
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  autoComplete="new-password"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="confirm">Confirm password</Label>
                <Input
                  id="confirm"
                  type="password"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  required
                  autoComplete="new-password"
                />
              </div>
              {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
              <Button type="submit" className="w-full" disabled={loading}>
                {loading ? 'Creating account…' : 'Create account'}
              </Button>
            </form>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
