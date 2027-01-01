import { Section } from '@/components/admin/Section'
import { QueryError } from '@/components/QueryError'
import { SettingRow, StepUpLock, Toggle } from '@/pages/admin/settings/primitives'
import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getSAMLConfig, saveSAMLConfig } from '@/api/admin'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { EarlierProviderLinks, KeepLinks } from '@/pages/admin/settings/sections/SSOLinks'
import { SSOMFAClaimWarning } from '@/pages/admin/settings/sections/SSOMFAClaimWarning'
import { cn } from '@/lib/utils'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

// A value to read out to someone else, with a button that puts it on the
// clipboard. The result is said in a status line, which screen readers announce:
// "Copied" only once the write has gone through, and a short instruction when it
// has not (navigator.clipboard does not exist on a plain-http site that is not
// localhost, and a refused permission rejects).
function CopyValue({ label, value }: { label: string; value: string }) {
  const [result, setResult] = useState<'copied' | 'failed' | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  if (!value) return null
  async function copy() {
    clearTimeout(timer.current)
    try {
      await navigator.clipboard.writeText(value)
      setResult('copied')
    } catch {
      setResult('failed')
    }
    timer.current = setTimeout(() => setResult(null), 4000)
  }
  return (
    <div className="flex flex-col gap-1 sm:flex-row sm:items-center sm:gap-3">
      <span className="text-xs font-medium text-fg-faint sm:w-20 sm:shrink-0">{label}</span>
      <code className="min-w-0 flex-1 font-mono text-xs text-fg-soft wrap-anywhere">{value}</code>
      <div className="flex items-center gap-2">
        <Button type="button" variant="outline" size="sm" aria-label={`Copy ${label}`} onClick={copy}>
          Copy
        </Button>
        <span role="status" className={cn('text-xs', result === 'failed' ? 'text-danger-fg' : 'text-success-fg')}>
          {result === 'copied' && 'Copied'}
          {result === 'failed' && 'Copy failed, select the text'}
        </span>
      </div>
    </div>
  )
}

// A calendar day in the reader's locale; an expiry is read as a date, and its
// time of day is not worth the width on a phone.
function formatDay(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { year: 'numeric', month: 'long', day: 'numeric' })
}

function SAMLSection({ signRequests, onDirtyChange, onUnsavedChange }: {
  signRequests: boolean
  // Whether the form holds something "Save SAML config" has not sent yet.
  onDirtyChange: (dirty: boolean) => void
  // Whether the form holds text that is not saved, for the page's leave guard
  // (#885). Both boxes count, shown or not. Not while this form's own save runs:
  // that save may open "Confirm it's you", which leaves for the identity provider.
  onUnsavedChange?: (unsaved: boolean) => void
}) {
  const qc = useQueryClient()
  const certFileRef = useRef<HTMLInputElement>(null)
  const keyFileRef = useRef<HTMLInputElement>(null)
  const metadataFileRef = useRef<HTMLInputElement>(null)

  const [metadataSource, setMetadataSource] = useState<'url' | 'xml'>('url')
  const [metadataURL, setMetadataURL] = useState('')
  const [metadataXML, setMetadataXML] = useState('')
  const [certPEM, setCertPEM] = useState('')
  const [keyPEM, setKeyPEM] = useState('')
  const [saveError, setSaveError] = useState('')
  const [saved, setSaved] = useState(false)
  const [warning, setWarning] = useState('')
  const [keepLinks, setKeepLinks] = useState(false)
  // The administrator is replacing the generated pair with their own: only
  // then are the upload controls on the page.
  const [replacing, setReplacing] = useState(false)
  const [confirmRegenerate, setConfirmRegenerate] = useState(false)
  const [regenerateError, setRegenerateError] = useState('')
  const [regenerated, setRegenerated] = useState(false)

  const query = useQuery({
    queryKey: ['admin', 'saml'],
    queryFn: getSAMLConfig,
  })
  const { data: saml, isPending } = query

  /* The effects below seed local form state from a react-query result. That is
     the cascading-render pattern react-hooks/set-state-in-effect warns about
     (https://react.dev/learn/you-might-not-need-an-effect). Suppressed here,
     not refactored: switching the lint gate on should not also change how the
     admin forms behave. TODO: derive the state, or remount the form with a key.
     eslint-disable-next-line is not enough — the rule reports at each setState
     call, so the whole effect is wrapped. */
  /* eslint-disable react-hooks/set-state-in-effect */
  useEffect(() => {
    if (saml) {
      setMetadataURL(saml.metadata_url)
      setMetadataXML(saml.metadata_xml)
      setMetadataSource(saml.metadata_xml ? 'xml' : 'url')
    }
  }, [saml])
  /* eslint-enable react-hooks/set-state-in-effect */

  // New metadata can name another provider; which one, only the server can read.
  const providerMayChange = !!saml && (metadataSource === 'url'
    ? metadataURL !== saml.metadata_url || !!saml.metadata_xml
    : metadataXML !== saml.metadata_xml)
  const dirty = providerMayChange || (replacing && !!(certPEM || keyPEM))
  useEffect(() => onDirtyChange(dirty), [dirty, onDirtyChange])

  function readFile(file: File, setter: (v: string) => void) {
    const reader = new FileReader()
    reader.onload = (e) => setter((e.target?.result as string) ?? '')
    reader.readAsText(file)
  }

  const saveMutation = useMutation({
    // The certificate and key are the server's to make (when the metadata is
    // first saved), so a save sends neither unless the administrator is
    // replacing them with their own, and then whichever of the two they gave
    // (the server refuses a half pair and says so). key_pem is never returned by
    // getSAMLConfig, and a save that omits it keeps the stored key (see #300).
    mutationFn: () => saveSAMLConfig({
      // One source or the other, never both: the server refuses a save that
      // leaves both set, so the unchosen one is cleared explicitly.
      metadata_url: metadataSource === 'url' ? metadataURL : '',
      metadata_xml: metadataSource === 'xml' ? metadataXML : '',
      ...(replacing && certPEM ? { cert_pem: certPEM } : {}),
      ...(replacing && keyPEM ? { key_pem: keyPEM } : {}),
      ...(providerMayChange && keepLinks && saml?.provider ? { keep_links_from: saml.provider } : {}),
    }),
    onSuccess: async (res) => {
      setSaved(true)
      setSaveError('')
      // The key is write-only: once saved it does not stay in the page, and the
      // next save leaves it out (the server keeps the stored one). The upload
      // controls go away with it.
      setCertPEM('')
      setKeyPEM('')
      setKeepLinks(false)
      setReplacing(false)
      setRegenerated(false)
      setWarning(res.warning ?? '')
      setTimeout(() => setSaved(false), 3000)
      // Awaited: the save stays pending until the form holds the saved config,
      // so a tab click just after it does not ask about what was just saved.
      await qc.invalidateQueries({ queryKey: ['admin', 'saml'] })
      // The same save changed the saml_* settings the page's dump carries.
      qc.invalidateQueries({ queryKey: ['admin', 'settings'] })
      // Whether SAML is loaded decides the "SAML is required but is not working"
      // notice in the server problems bar; it must not wait for a refocus.
      qc.invalidateQueries({ queryKey: ['security-warnings'] })
    },
    onError: (err) => setSaveError(extractError(err)),
  })

  // Both boxes are kept, so text in the one not shown is an edit too. The
  // provider-change test (dirty) is not widened: it drives the signed-requests lock.
  const typed = !!saml && (metadataURL !== saml.metadata_url || metadataXML !== saml.metadata_xml)
  const unsaved = (dirty || typed) && !saveMutation.isPending
  useEffect(() => onUnsavedChange?.(unsaved), [unsaved, onUnsavedChange])

  // A new pair, replacing the stored one. Sent alone: the server refuses it
  // together with an upload, and the metadata form's own edits are not part of
  // it (they are saved by Save SAML config).
  const regenerateMutation = useMutation({
    mutationFn: () => saveSAMLConfig({ regenerate_cert: true }),
    onSuccess: (res) => {
      setConfirmRegenerate(false)
      setRegenerateError('')
      setRegenerated(true)
      setReplacing(false)
      setWarning(res.warning ?? '')
      qc.invalidateQueries({ queryKey: ['admin', 'saml'] })
      qc.invalidateQueries({ queryKey: ['admin', 'settings'] })
      // The reload with the new pair can be what makes SAML work.
      qc.invalidateQueries({ queryKey: ['security-warnings'] })
    },
    onError: (err) => setRegenerateError(extractError(err)),
  })

  function startReplacing() {
    setCertPEM('')
    setKeyPEM('')
    setReplacing(true)
  }

  function stopReplacing() {
    setCertPEM('')
    setKeyPEM('')
    setReplacing(false)
  }

  // Pending, not loading: offline at load the read is paused, and would draw the
  // empty form below.
  if (isPending) return <div className="py-4 text-center text-sm text-fg-faint">Loading…</div>

  // A save from a form that was never filled would send both metadata keys blank.
  if (saml === undefined && query.isError) {
    return <div className="px-5 py-4"><QueryError query={query} what="SAML settings" /></div>
  }

  return (
    <div className="space-y-4 px-5 py-4">
      <span className={cn(
        'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
        saml?.configured ? 'bg-success-soft text-success-fg-strong' : 'bg-muted text-fg-muted'
      )}>
        {saml?.configured ? 'Configured' : 'Not configured'}
      </span>

      {/* What the identity provider is told about this server. Shown before
          SAML is configured too: the IdP is usually set up first, and these are
          what it asks for. */}
      <div className="space-y-2">
        <p className="text-sm font-medium text-fg-soft">Give these to your identity provider</p>
        <CopyValue label="Entity ID" value={saml?.sp_metadata_url ?? ''} />
        <CopyValue label="ACS URL" value={saml?.sp_acs_url ?? ''} />
      </div>

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium text-fg-soft">IdP metadata</legend>
        <div className="flex items-center gap-4 text-sm text-fg-soft">
          <label className="flex items-center gap-1.5">
            <input type="radio" name="saml-metadata-source" checked={metadataSource === 'url'}
              onChange={() => setMetadataSource('url')} />
            URL
          </label>
          <label className="flex items-center gap-1.5">
            <input type="radio" name="saml-metadata-source" checked={metadataSource === 'xml'}
              onChange={() => setMetadataSource('xml')} />
            XML
          </label>
        </div>
        {metadataSource === 'url' ? (
          <div className="space-y-1">
            <label htmlFor="saml-metadata-url" className="block text-sm text-fg-muted">IdP metadata URL</label>
            <Input
              id="saml-metadata-url"
              placeholder="https://idp.example.com/saml/metadata"
              value={metadataURL}
              onChange={(e) => setMetadataURL(e.target.value)}
              className="max-w-lg font-mono text-sm"
            />
          </div>
        ) : (
          <div className="space-y-1">
            <label htmlFor="saml-metadata-xml" className="block text-sm text-fg-muted">IdP metadata XML</label>
            <textarea
              id="saml-metadata-xml"
              rows={10}
              placeholder="<EntityDescriptor …>"
              className="w-full max-w-lg rounded border border-border-strong bg-background p-2 font-mono text-xs text-fg-muted"
              value={metadataXML}
              onChange={(e) => setMetadataXML(e.target.value)}
            />
            <div>
              <Button variant="outline" size="sm" onClick={() => metadataFileRef.current?.click()}>Upload .xml</Button>
            </div>
            <input ref={metadataFileRef} type="file" accept=".xml,application/xml,text/xml"
              aria-label="IdP metadata XML file" className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) readFile(f, setMetadataXML)
                // So the same file can be chosen again after an edit.
                e.target.value = ''
              }} />
            <p className="max-w-lg text-xs text-fg-faint">
              Paste the metadata XML, or upload the file your identity provider gave you. It is checked when you save,
              and shown here again afterwards. It is not refreshed: when your identity provider&apos;s signing
              certificate changes, paste its new metadata.
            </p>
          </div>
        )}
      </fieldset>

      <div className="space-y-2">
        <p className="text-sm font-medium text-fg-soft">SP certificate</p>
        {saml?.cert_pem ? (
          <div className="space-y-2">
            <p className="text-sm text-fg-soft">
              <span className="font-medium">{saml.cert_generated ? 'Generated automatically' : 'Uploaded certificate'}</span>
              {saml.cert_not_after && <span className="text-fg-faint"> · Expires {formatDay(saml.cert_not_after)}</span>}
            </p>
            <div className="flex flex-wrap items-center gap-2">
              <a
                href={`data:application/x-pem-file;charset=utf-8,${encodeURIComponent(saml.cert_pem)}`}
                download="saml-sp-certificate.pem"
                className="inline-flex h-8 items-center justify-center rounded-md border border-input bg-background px-3 text-xs font-medium hover:bg-accent hover:text-accent-foreground"
              >
                Download certificate
              </a>
              {!replacing && (
                <Button type="button" variant="outline" size="sm" onClick={startReplacing}>Replace…</Button>
              )}
              <Button type="button" variant="outline" size="sm" onClick={() => { setRegenerateError(''); setConfirmRegenerate(true) }}>
                Regenerate
              </Button>
            </div>
            <p className="max-w-lg text-xs text-fg-faint">
              Your identity provider may ask for this certificate. The private key is kept on the server and is never shown.
            </p>
            {regenerated && <p role="status" className="text-sm text-success-fg">New certificate generated. Give it to your identity provider if it saved the old one.</p>}
          </div>
        ) : (
          <div className="space-y-2">
            <p className="max-w-lg text-sm text-fg-muted">
              A certificate and private key are created automatically when you save the identity provider&apos;s metadata.
            </p>
            {!replacing && (
              <Button type="button" variant="outline" size="sm" onClick={startReplacing}>Replace…</Button>
            )}
          </div>
        )}

        {replacing && (
          <div className="space-y-3 rounded-md border border-border bg-card p-3">
            <p className="max-w-lg text-xs text-fg-faint">
              Use your own certificate and private key instead. Upload both; they are saved together by Save SAML config.
            </p>
            <div className="space-y-1">
              <label className="block text-sm font-medium text-fg-soft">Certificate (PEM)</label>
              <div className="flex items-center gap-2">
                <Button variant="outline" size="sm" onClick={() => certFileRef.current?.click()}>Upload .pem / .crt</Button>
                {certPEM && <span title={certPEM} className="text-xs text-fg-faint truncate max-w-xs font-mono">{certPEM.split('\n')[0]}…</span>}
              </div>
              <input ref={certFileRef} type="file" accept=".pem,.crt,.cer" className="hidden"
                aria-label="SP certificate file"
                onChange={(e) => {
                  const f = e.target.files?.[0]
                  if (f) readFile(f, setCertPEM)
                  // So the same file can be chosen again after an edit.
                  e.target.value = ''
                }} />
              {certPEM && (
                <textarea rows={4}
                  aria-label="SP certificate"
                  className="mt-1 w-full max-w-lg rounded border border-border-strong bg-background p-2 font-mono text-xs text-fg-muted"
                  value={certPEM} onChange={(e) => setCertPEM(e.target.value)} />
              )}
            </div>
            <div className="space-y-1">
              <label className="block text-sm font-medium text-fg-soft">Private key (PEM)</label>
              <div className="flex items-center gap-2">
                <Button variant="outline" size="sm" onClick={() => keyFileRef.current?.click()}>Upload .pem / .key</Button>
                {keyPEM && <span className="text-xs text-fg-faint font-mono">{keyPEM.split('\n')[0]}…</span>}
              </div>
              <input ref={keyFileRef} type="file" accept=".pem,.key" className="hidden"
                aria-label="SP private key file"
                onChange={(e) => {
                  const f = e.target.files?.[0]
                  if (f) readFile(f, setKeyPEM)
                  e.target.value = ''
                }} />
              {keyPEM && (
                <textarea rows={4}
                  aria-label="SP private key"
                  className="mt-1 w-full max-w-lg rounded border border-border-strong bg-background p-2 font-mono text-xs text-fg-muted"
                  value={keyPEM} onChange={(e) => setKeyPEM(e.target.value)} />
              )}
            </div>
            <Button type="button" variant="ghost" size="sm" onClick={stopReplacing}>Cancel</Button>
          </div>
        )}
      </div>

      <ConfirmDialog
        open={confirmRegenerate}
        onOpenChange={(open) => { if (!regenerateMutation.isPending) setConfirmRegenerate(open) }}
        title="Regenerate the SP certificate?"
        description={
          <>
            This creates a new certificate and private key and replaces the current ones, and SAML is reloaded with them
            at once. If your identity provider saved the current certificate, it must be given the new certificate
            (download it afterwards) or sign-in through it may stop working.
            {signRequests && ' Sign-in requests are signed with this key: if your provider refuses requests it cannot check, turn that off there first.'}
          </>
        }
        confirmLabel="Regenerate"
        destructive={false}
        isPending={regenerateMutation.isPending}
        error={regenerateError}
        onConfirm={() => regenerateMutation.mutate()}
      />

      {providerMayChange && (
        <KeepLinks links={saml?.links} current={saml?.provider ?? ''} checked={keepLinks} onChange={setKeepLinks} />
      )}
      {/* Set up but not loaded: which provider is in use is not known. */}
      <EarlierProviderLinks protocol="saml" links={saml?.links}
        current={saml?.provider || (saml?.metadata_url || saml?.metadata_xml ? undefined : '')} />

      <div className="flex items-center gap-3 pt-1">
        <Button size="sm" onClick={() => saveMutation.mutate()} disabled={saveMutation.isPending}>
          {saveMutation.isPending ? 'Saving…' : 'Save SAML config'}
        </Button>
        {/* Every save of this form asks (Appendix B): whichever of these changed. */}
        <StepUpLock settingKey={['saml_enabled', 'saml_metadata_url', 'saml_metadata_xml', 'saml_cert_pem', 'saml_key_pem']} />
        {saveError && <p role="alert" className="text-sm text-danger-fg">{saveError}</p>}
        {saved && !warning && <p className="text-sm text-success-fg">SAML config saved.</p>}
        {warning && <p className="text-sm text-warning-fg">{warning}</p>}
      </div>
    </div>
  )
}

// The administrator's word that the identity provider refuses unsigned sign-in
// requests, which this server cannot see. Not part of the page's draft: it is
// saved at once, about the configuration that is running.
function ProviderRequiresSigned({ formDirty }: { formDirty: boolean }) {
  const qc = useQueryClient()
  // The same query the form above draws from.
  const { data: saml } = useQuery({ queryKey: ['admin', 'saml'], queryFn: getSAMLConfig })
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState('')
  const save = useMutation({
    mutationFn: (required: boolean) => saveSAMLConfig({ idp_requires_signed: required }),
    onSuccess: () => {
      setAsking(false)
      setError('')
      qc.invalidateQueries({ queryKey: ['admin', 'saml'] })
      qc.invalidateQueries({ queryKey: ['security-warnings'] })
    },
    onError: (err) => setError(extractError(err)),
  })

  if (!saml?.configured) return null

  return (
    <div className="space-y-2 px-5 pb-4">
      {saml.idp_requires_signed ? (
        <>
          <p className="text-sm text-success-fg">Confirmed: your identity provider requires signed requests.</p>
          <Button type="button" variant="outline" size="sm" disabled={save.isPending} onClick={() => save.mutate(false)}>
            Withdraw
          </Button>
        </>
      ) : (
        <>
          <p className="max-w-lg text-sm text-fg-muted">
            SAML can&apos;t be used to confirm it&apos;s you until your identity provider refuses unsigned sign-in
            requests. Turn that on at the provider, sign in once in another browser, then confirm here.
          </p>
          <Button type="button" variant="outline" size="sm" disabled={formDirty} onClick={() => { setError(''); setAsking(true) }}>
            My provider requires signed requests
          </Button>
        </>
      )}
      {error && !asking && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
      <ConfirmDialog
        open={asking}
        onOpenChange={(open) => { if (!save.isPending) setAsking(open) }}
        title="Confirm your identity provider's setting?"
        description="Confirm only if you have seen this setting turned on at your identity provider. This server cannot check it. Keycloak must be version 26.8.3 or later."
        confirmLabel="Confirm"
        destructive={false}
        isPending={save.isPending}
        error={error}
        onConfirm={() => save.mutate(true)}
      />
    </div>
  )
}

export function SAMLSettingsSection({ draft, onUnsavedChange }: {
  draft: SettingsDraft
  onUnsavedChange?: (unsaved: boolean) => void
}) {
  const { bool, setBool, str, setStr, stored } = draft
  // On for good: the server refuses to turn it off.
  const signingOn = stored?.saml_sign_requests === true
  const [formDirty, setFormDirty] = useState(false)
  return (
    <Section title="SAML">
      <div>
        <div className="bg-subtle">
          <div className="px-5 pt-3 pb-0">
            <p className="text-xs font-medium uppercase tracking-wider text-fg-faint">SAML configuration</p>
          </div>
          <SAMLSection signRequests={signingOn} onDirtyChange={setFormDirty} onUnsavedChange={onUnsavedChange} />
        </div>
        <div className="border-t">
          <SettingRow
            settingKey="saml_mfa_profile"
            label="MFA claims from your identity provider"
            description="Which authentication contexts your identity provider sends count as a second factor having been used. Microsoft Entra ID's authnmethodsreferences claim always counts, whatever is chosen here. An authentication context never makes a sign-in count as a passkey. Saved by the page's Save changes."
          >
            <Select
              className="w-72 max-w-full"
              aria-label="MFA claims from your identity provider"
              value={str('saml_mfa_profile') || 'none'}
              onChange={(e) => setStr('saml_mfa_profile', e.target.value)}
            >
              <option value="none">Do not read the authentication context</option>
              <option value="standard">Standard: the four contexts that say two factors</option>
              <option value="entra">Microsoft Entra ID: standard, plus one-time codes and hardware-bound keys</option>
              <option value="entra-pki-only">Microsoft Entra ID: standard, plus hardware-bound keys (no one-time codes)</option>
            </Select>
          </SettingRow>
          <div className="px-5 pb-4">
            <SSOMFAClaimWarning />
          </div>
        </div>
        <div className="border-t">
          <SettingRow
            settingKey="saml_sign_requests"
            label="Sign sign-in requests"
            description="Signs every request sent to your identity provider with the SP certificate above. Give the provider that certificate first. SAML can be used for “Confirm it's you” only once the provider is also set to refuse unsigned requests and you have confirmed that below. Once saved, it cannot be turned off here."
          >
            <Toggle
              label="Sign sign-in requests"
              checked={bool('saml_sign_requests')}
              disabled={signingOn}
              onChange={(v) => setBool('saml_sign_requests', v)}
            />
          </SettingRow>
          {signingOn && <ProviderRequiresSigned formDirty={formDirty} />}
          <SettingRow
            settingKey="saml_auth_time_attribute"
            label="Sign-in time attribute"
            description="Optional. The SAML attribute in which your identity provider sends the time the person last signed in, in seconds since 1970. On Keycloak, add a “User Session Note” mapper for the note AUTH_TIME and enter its attribute name here. When this is set, “Confirm it's you” through SAML uses that time and is refused without it. Use an attribute that people cannot edit themselves."
          >
            <Input
              className="w-72 max-w-full"
              aria-label="Sign-in time attribute"
              placeholder="auth_time"
              value={str('saml_auth_time_attribute')}
              onChange={(e) => setStr('saml_auth_time_attribute', e.target.value)}
            />
          </SettingRow>
        </div>
        <div className="border-t">
          <SettingRow
            settingKey="saml_enabled"
            label="Require SAML for staff and users"
            description='SAML is switched on by "Save SAML config" above, not by this switch. This switch only turns off password and OIDC sign-in for staff and users (administrators keep both). Existing staff and users are linked to their account, by email address, the first time they sign in with SAML (not if the account is disabled, is tied to OIDC, or has an address off the allowed-domains list); administrators are never linked. Saved by Save changes, not by Save SAML config.'
          >
            <Toggle
              label="Require SAML for staff and users"
              checked={bool('saml_enabled')}
              onChange={(v) => setBool('saml_enabled', v)}
            />
          </SettingRow>
        </div>
      </div>
    </Section>
  )
}
