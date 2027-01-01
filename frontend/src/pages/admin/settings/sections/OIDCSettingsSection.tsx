import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getOIDCConfig, saveOIDCConfig } from '@/api/admin'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { Section } from '@/components/admin/Section'
import { QueryError } from '@/components/QueryError'
import { SettingRow, StepUpLock, Toggle } from '@/pages/admin/settings/primitives'
import { EarlierProviderLinks, KeepLinks } from '@/pages/admin/settings/sections/SSOLinks'
import { SSOMFAClaimWarning } from '@/pages/admin/settings/sections/SSOMFAClaimWarning'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

// ── OIDC section ─────────────────────────────────────────────────────────────

// onUnsavedChange says whether the form holds an edit "Save OIDC config" has not
// sent (#885). It is not counted while this form's own save runs, which may open
// "Confirm it's you" at the identity provider: see SAMLSection.
function OIDCSection({ onUnsavedChange }: { onUnsavedChange?: (unsaved: boolean) => void }) {
  const qc = useQueryClient()

  const [issuerURL, setIssuerURL] = useState('')
  const [clientID, setClientID] = useState('')
  const [clientSecret, setClientSecret] = useState('')
  const [enabled, setEnabled] = useState(false)
  const [saveError, setSaveError] = useState('')
  const [saved, setSaved] = useState(false)
  const [warning, setWarning] = useState('')
  const [keepLinks, setKeepLinks] = useState(false)

  const query = useQuery({
    queryKey: ['admin', 'oidc'],
    queryFn: getOIDCConfig,
  })
  const { data: oidc, isPending } = query

  /* Same pattern as the SAML effect above — see the note there. Suppressed, not
     refactored, so enabling the lint gate does not change admin form behaviour. */
  /* eslint-disable react-hooks/set-state-in-effect */
  useEffect(() => {
    if (oidc) {
      setIssuerURL(oidc.issuer_url ?? '')
      setClientID(oidc.client_id ?? '')
      setClientSecret('')
      setEnabled(oidc.enabled ?? false)
    }
  }, [oidc])
  /* eslint-enable react-hooks/set-state-in-effect */

  const issuerChanged = !!oidc?.issuer_url && issuerURL !== '' && issuerURL !== oidc.issuer_url

  const saveMutation = useMutation({
    mutationFn: () =>
      saveOIDCConfig({
        enabled,
        issuer_url: issuerURL,
        client_id: clientID,
        client_secret: clientSecret,
        ...(issuerChanged && keepLinks ? { keep_links_from: oidc.issuer_url } : {}),
      }),
    onSuccess: async (res) => {
      setSaved(true)
      setSaveError('')
      setWarning(res.warning ?? '')
      setClientSecret('')
      setKeepLinks(false)
      // Awaited, as SAMLSection: a tab click just after the save is not an edit.
      await qc.invalidateQueries({ queryKey: ['admin', 'oidc'] })
      // The same save changed the oidc_* settings the page's dump carries.
      qc.invalidateQueries({ queryKey: ['admin', 'settings'] })
      // Several server notices are about OIDC; they must not wait for a refocus.
      qc.invalidateQueries({ queryKey: ['security-warnings'] })
      setTimeout(() => setSaved(false), 3000)
    },
    onError: (err) => {
      setSaveError(extractError(err))
      setWarning('')
      setSaved(false)
    },
  })

  // The same fallbacks as the seeding effect above, so a loaded form is not an edit.
  const unsaved = oidc !== undefined && !saveMutation.isPending && (
    issuerURL !== (oidc.issuer_url ?? '') ||
    clientID !== (oidc.client_id ?? '') ||
    enabled !== (oidc.enabled ?? false) ||
    clientSecret !== ''
  )
  useEffect(() => onUnsavedChange?.(unsaved), [unsaved, onUnsavedChange])

  // Pending, not loading: offline at load the read is paused, and would draw the
  // empty form below.
  if (isPending) {
    return <div className="py-4 text-center text-sm text-fg-faint">Loading…</div>
  }

  // Every save sends every field, so a form that was never filled would switch
  // OIDC off and blank the issuer and client id.
  if (oidc === undefined && query.isError) {
    return <div className="px-5 py-4"><QueryError query={query} what="OIDC settings" /></div>
  }

  const redirectURL = oidc?.redirect_url ?? ''
  const configured = oidc?.configured ?? false

  return (
    <div className="space-y-4 px-5 py-4">
      <div className="flex flex-wrap items-center gap-3">
        <span className={cn(
          'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
          configured ? 'bg-success-soft text-success-fg-strong' : 'bg-muted text-fg-muted'
        )}>
          {configured ? 'Configured' : 'Not configured'}
        </span>

        {configured && (
          <span className="text-xs text-fg-faint">
            Redirect URL:{' '}
            <button
              type="button"
              className="font-mono text-left text-link underline decoration-dotted hover:decoration-solid wrap-anywhere"
              onClick={() => navigator.clipboard.writeText(redirectURL)}
              title="Copy to clipboard"
            >
              {redirectURL}
            </button>
          </span>
        )}
      </div>

      {configured && enabled && oidc?.live === false && (
        <p role="status" className="text-sm text-warning-fg">
          The saved configuration is not running, so nobody can sign in with OIDC. The identity provider
          did not answer, or its discovery document was refused. Saving tries again now; so does the
          server, at first every hour, then less often (about every eight hours at most).
        </p>
      )}

      <div className="space-y-1">
        <label className="block text-sm font-medium text-fg-soft">
          Enable OIDC login
        </label>
        <Toggle label="Enable OIDC login" checked={enabled} onChange={setEnabled} />
      </div>

      <div className="space-y-1">
        <label htmlFor="oidc-issuer-url" className="block text-sm font-medium text-fg-soft">
          Issuer URL
        </label>
        <Input
          autoComplete="off"
          data-1p-ignore
          data-lpignore="true"
          data-bwignore="true"
          data-form-type="other"
          id="oidc-issuer-url"
          placeholder="https://login.example.com"
          value={issuerURL}
          onChange={(e) => setIssuerURL(e.target.value)}
          className="max-w-lg font-mono text-sm"
        />
        <p className="text-xs text-fg-faint">
          The OpenID Connect issuer URL for your identity provider. It must be https: its discovery
          document tells Go Help Desk where to send the client secret and the sign-in code, and a save
          is refused when that document cannot be loaded or names an endpoint that is not https. For a
          provider whose certificate comes from a private CA, add that CA to the server&apos;s trust
          store (for example with SSL_CERT_FILE).
        </p>
      </div>

      <div className="space-y-1">
        <label htmlFor="oidc-client-id" className="block text-sm font-medium text-fg-soft">
          Client ID
        </label>
        <Input
          autoComplete="off"
          data-1p-ignore
          data-lpignore="true"
          data-bwignore="true"
          data-form-type="other"
          id="oidc-client-id"
          placeholder="your-client-id"
          value={clientID}
          onChange={(e) => setClientID(e.target.value)}
          className="max-w-lg font-mono text-sm"
        />
      </div>

      <div className="space-y-1">
        <label htmlFor="oidc-client-secret" className="block text-sm font-medium text-fg-soft">
          Client secret
          {configured && !clientSecret && (
            <span className="ml-2 text-xs font-normal text-fg-faint">
              already configured
            </span>
          )}
        </label>
        <Input
          id="oidc-client-secret"
          type="password"
          autoComplete="new-password"
          data-1p-ignore
          data-lpignore="true"
          data-bwignore="true"
          data-form-type="other"
          placeholder={configured ? 'Leave blank to keep existing secret' : 'Client secret'}
          value={clientSecret}
          onChange={(e) => setClientSecret(e.target.value)}
          className="max-w-lg font-mono text-sm"
        />
      </div>

      {redirectURL && (
        <div className="space-y-1">
          <label className="block text-sm font-medium text-fg-soft">
            Redirect URL
          </label>
          <div className="flex items-center gap-2">
            <div className="min-w-0 w-full max-w-lg rounded border border-border bg-subtle px-3 py-2 font-mono text-sm text-fg-muted wrap-anywhere">
              {redirectURL}
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => navigator.clipboard.writeText(redirectURL)}
            >
              Copy
            </Button>
          </div>
          <p className="text-xs text-fg-faint">
            Automatically generated by Go Help Desk. Add this URL to your OIDC provider.
          </p>
        </div>
      )}

      {issuerChanged && (
        <KeepLinks links={oidc.links} current={oidc.issuer_url} checked={keepLinks} onChange={setKeepLinks} />
      )}
      <EarlierProviderLinks protocol="oidc" links={oidc?.links} current={oidc?.issuer_url ?? ''} />

      <div className="flex items-center gap-3 pt-2">
        <Button
          onClick={() => saveMutation.mutate()}
          disabled={saveMutation.isPending}
        >
          {saveMutation.isPending ? 'Saving…' : 'Save OIDC config'}
        </Button>
        {/* Every save of this form asks (Appendix B): whichever of these changed. */}
        <StepUpLock settingKey={['oidc_enabled', 'oidc_issuer_url', 'oidc_client_id', 'oidc_client_secret', 'oidc_redirect_url']} />

        {saveError && (
          <p role="alert" className="text-sm text-danger-fg">{saveError}</p>
        )}

        {saved && !warning && (
          <p className="text-sm text-success-fg">
            OIDC config saved.
          </p>
        )}
        {warning && <p className="text-sm text-warning-fg">{warning}</p>}
      </div>
    </div>
  )
}

// The form has its own query and save (#674). The MFA profile is a setting, so
// it is the one thing here that is in the page's draft and saved by its Save.
export function OIDCSettingsSection({ draft, onUnsavedChange }: {
  draft: SettingsDraft
  onUnsavedChange?: (unsaved: boolean) => void
}) {
  const { str, setStr } = draft
  return (
    <Section title="OIDC / OpenID Connect">
      <div>
        <OIDCSection onUnsavedChange={onUnsavedChange} />
        <div className="border-t">
          <SettingRow
            settingKey="oidc_mfa_profile"
            label="MFA claims from your OIDC provider"
            description="Which of the claims your identity provider sends count as a second factor having been used. The amr value mfa always counts, whatever is chosen here, and so do fido and hwk, which also count as a passkey. Standard also counts the authentication context (acr) of the REFEDS MFA profile, https://refeds.org/profile/mfa. Two factors also counts amr that names two different kinds of method, such as pwd with otp, which is what Keycloak's AMR mapper sends after a one-time code. A password alone, sms, tel and a numeric acr never count, and a claim never makes a sign-in count as a passkey. Saved by the page's Save changes."
          >
            <Select
              className="w-72 max-w-full"
              aria-label="MFA claims from your OIDC provider"
              value={str('oidc_mfa_profile') || 'none'}
              onChange={(e) => setStr('oidc_mfa_profile', e.target.value)}
            >
              <option value="none">Read the amr value mfa only</option>
              <option value="standard">Standard: mfa, and the REFEDS MFA context</option>
              <option value="factors">Two factors: standard, plus two different kinds of method in amr</option>
            </Select>
          </SettingRow>
          <div className="px-5 pb-4">
            <SSOMFAClaimWarning />
          </div>
        </div>
      </div>
    </Section>
  )
}
