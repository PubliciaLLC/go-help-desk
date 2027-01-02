import { useState, type ReactNode } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { revertEmailTemplate, securityWarningsQuery, updateSettings } from '@/api/admin'
import type { BrokenEmailTemplate } from '@/api/admin'
import { extractError } from '@/api/client'
import { ServerNoticeBar, type Notice } from '@/components/ServerNoticeBar'

interface InsecureConfigBannerProps {
  /** Only administrators can see or fix this, so only they are asked. */
  isAdmin: boolean
}

// The release the administrator last dismissed (#170). Per browser, and by
// version, so the next release brings the notice back. Storage can be blocked
// or absent; the notice then simply returns on each load, which is harmless.
const DISMISSED_UPDATE_KEY = 'ghd.update-notice-dismissed'

// The documentation section on changing SESSION_SECRET (#891). The website
// provides it: docs/getting-started.html, with id="change-session-secret".
const SESSION_SECRET_STEPS_URL = 'https://gohelpdesk.org/docs/getting-started#change-session-secret'

// What each insecure value really exposes (#891). Named, so a notice that lists
// both says which impact goes with which value.
const INSECURE_IMPACT: Record<string, string> = {
  SESSION_SECRET: 'Anyone who knows SESSION_SECRET can forge sign-in sessions, and anyone with a copy of the database can read the secrets stored in it.',
  JWT_SECRET: 'Anyone who knows JWT_SECRET can forge OAuth access tokens.',
}

function readDismissedUpdate(): string | null {
  try {
    return localStorage.getItem(DISMISSED_UPDATE_KEY)
  } catch {
    return null
  }
}

/**
 * Warns administrators that this instance is running on secrets published in
 * the repository, or that its attachment scanner is not doing what its
 * configuration says it should.
 *
 * The secrets warning: a copied docker/.env.example starts cleanly — its
 * SESSION_SECRET is 47 characters, so the 32-character minimum does not catch
 * it. The result is a working instance whose session cookies and API tokens
 * anyone can forge, the worst combination, because nothing appears wrong.
 *
 * The scanner warning (#176): GET /admin/security-warnings has always
 * carried a live reachability check against the configured scanner, with a
 * plain-English sentence for what it means for uploads right now — but
 * nothing in the UI read it, so an administrator whose ClamAV was down found
 * out only when uploads started failing, or — worse, on a permissive policy —
 * did not find out at all, because files were being stored unscanned and the
 * admin screen said nothing. Shown only when the operator's own policy
 * intends scanning (`policy !== 'off'`) and the live ping failed: an operator
 * who deliberately turned scanning off already sees that choice in Settings
 * and does not need a standing alarm about it.
 *
 * The OAuth clients warning (#420): with ticket scope enforcement on, a client
 * whose service user is in no group sees no tickets, and nothing else says so.
 * Its link is a plain anchor, not the router's Link: the banner's tests render
 * it with no router, and the full page load costs nothing here.
 *
 * Presentation: one slim bar, not a stack of banners. It says how many
 * problems there are (or names the one), expands to the full explanation of
 * each, and lets the admin hide a notice for the current session
 * (sessionStorage, keyed by notice id: it returns at the next sign-in while
 * the problem remains, so a failure cannot be silenced for good). Red is for
 * things that are broken now; configuration notices are amber.
 *
 * All shown to admins only. The backend deliberately keeps this off the
 * public /api/v1/site payload: announcing to anonymous visitors that sessions
 * are signed with a known key, or that uploads are going unscanned, is an
 * invitation rather than a warning. The query is gated on the same condition
 * so non-admins never fire a request that 403s.
 */
export function InsecureConfigBanner({ isAdmin }: InsecureConfigBannerProps) {
  // The options are shared with the dashboard's health card (securityWarningsQuery).
  const { data, refetch } = useQuery({ ...securityWarningsQuery, enabled: isAdmin })

  // #170: the opt-in update check found a newer release. Information, not a
  // problem, so it is an `info` notice, and its Hide outlasts the session: the
  // release hidden is remembered in localStorage until a newer one appears.
  const [dismissedUpdate, setDismissedUpdate] = useState(readDismissedUpdate)
  const update = data?.update && data.update.latest !== dismissedUpdate ? data.update : undefined

  const insecure = data?.insecure_secrets ?? []
  const scanning = data?.attachment_scanning
  const scannerDegraded = !!scanning && scanning.policy !== 'off' && !scanning.reachable
  // Always a failure: under `required` uploads are refused, under `permissive`
  // files are being stored unscanned right now.

  const staleOff = !!scanning?.stale_off
  const storage = data?.attachment_storage
  const storageBroken = !!storage && !storage.writable

  // #420: OAuth clients that see nothing. Names only; the page they link to
  // shows each client's groups and its service user.
  const blindClients = data?.oauth_clients_without_groups ?? []

  // 1.3.0 request policy: origins the guard refused, and webhooks signed with a
  // secret shorter than the server now accepts.
  const refusedOrigins = data?.origin_refused ?? []
  const shortSecrets = data?.webhook_short_secret ?? []

  const reopenTarget = data?.reopen_target
  const reopenInactive = !!reopenTarget?.inactive

  // An absent field is a server that predates it, which had no way to be off.
  const passkeys = data?.passkeys
  const passkeysOff = !!passkeys && !passkeys.available

  const email = data?.email
  // Email off is a choice for an install that uses nothing which sends mail,
  // so it is only a warning once signup or guest submission is on. Settings
  // shows the plain status either way.
  const emailOff = !!email && !email.enabled && (email.signup_without_email || email.guest_submission_without_email)
  const emailFailing = !!email && email.failing

  // #619: the IdP signing certificate. Expired is a failure (every SAML sign-in
  // is refused); about to expire is a configuration notice. The signature
  // carries the date, so a replaced certificate that is about to expire too
  // shows again after a Hide.
  const samlCert = data?.saml_idp_certificate
  // The hourly refresh declined to move the trust anchor on its own. The two
  // "changed" cases are red: sign-in still works on the old configuration, but
  // somebody served different metadata for the same URL.
  const samlRefresh = data?.saml_metadata_refresh

  // OIDC: a stored http issuer, and a stored redirect URL that is not BASE_URL's.
  const oidcIssuerHTTP = data?.oidc_issuer_http
  const oidcRedirect = data?.oidc_redirect_url_differs

  // "Require SAML for staff and users" is on and SAML is not loaded: staff and
  // users cannot sign in. Present only while that is true.
  const samlRequired = data?.saml_required_not_loaded

  // MCP connections. Plain booleans, always sent by a server that has them; an older one sends
  // neither, which reads as fine.
  const connectionsNeedHTTPS = data?.mcp_connections_need_https === true
  const proxiesUnset = data?.trusted_proxies_unset === true

  const unreadableSettings = data?.unreadable_settings ?? []
  // Saving what is enforced makes it the stored value. A setting that refuses
  // has no such value, and is set on its own page. The server marks what the
  // save will take; one setting it refuses would fail all of them.
  const keep = Object.fromEntries(
    unreadableSettings.filter((s) => s.saveable).map((s) => [s.key, s.value]),
  )
  // A value nobody can save is one the server keeps: it has no settings page.
  const noPage = unreadableSettings.filter((s) => s.value !== null && !s.saveable).map((s) => s.key)
  const saveEnforced = useMutation({
    mutationFn: () => updateSettings(keep),
    onSuccess: () => refetch(),
  })

  // Secrets at rest (1.3.0): stored secrets this start could not open (they read
  // as unset, and a webhook is paused), and secrets found in clear and sealed at
  // start. Both come from the start's report, so they hold until a restart.
  const unreadableSecrets = data?.secrets_at_rest?.unreadable ?? []
  const unreadableTOTP = data?.secrets_at_rest?.unreadable_totp_accounts ?? 0
  const plaintextSecrets = data?.secrets_at_rest?.plaintext ?? 0

  const notices: Notice[] = []
  // Most notices repeat their title as the heading of the explanation.
  const explain = (n: Omit<Notice, 'body'>, text: ReactNode) =>
    notices.push({ ...n, body: <><p className="font-semibold">{n.title}</p>{text}</> })
  if (update) {
    const title = `Version ${update.latest} is available (you run ${update.current})`
    notices.push({
      id: `update:${update.latest}`,
      severity: 'info',
      signature: '',
      title,
      hideScope: 'until the next release',
      onHide: () => {
        try {
          localStorage.setItem(DISMISSED_UPDATE_KEY, update.latest)
        } catch {
          // Hidden for this page view only.
        }
        setDismissedUpdate(update.latest)
      },
      body: (
        <p>
          {title}.{' '}
          <a className="font-medium underline" href={update.url} target="_blank" rel="noopener noreferrer">
            Release notes
          </a>
        </p>
      ),
    })
  }
  if (unreadableSettings.length > 0) {
    const keys = unreadableSettings.map((s) => s.key)
    const title = 'Stored settings cannot be read'
    explain({
      id: 'unreadable-settings',
      severity: 'failure',
      signature: keys.join(','),
      title,
    }, (
      <>
        <p className="mt-1">
          {keys.join(', ')}. The strict value is enforced until each is saved again, on its settings
          page{Object.keys(keep).length > 0 ? ' or with the button below' : ''}.
          {noPage.length > 0 && ` ${noPage.join(', ')}: no settings page, so it stays until corrected in the database.`}
        </p>
        {Object.keys(keep).length > 0 && (
          <button type="button" className="mt-1 font-medium underline" disabled={saveEnforced.isPending} onClick={() => saveEnforced.mutate()}>
            Save the values now enforced
          </button>
        )}
        {saveEnforced.isError && <p className="mt-1">{extractError(saveEnforced.error)}</p>}
      </>
    ))
  }
  if (insecure.length > 0) {
    // #891: SESSION_SECRET also seals the stored secrets, so changing it needs
    // `server rotate-secrets` when any are saved, not only a restart.
    // JWT_SECRET signs only OAuth access tokens, so changing it signs nobody out.
    const sessionSecret = insecure.includes('SESSION_SECRET')
    const impact = insecure.map((name) => INSECURE_IMPACT[name]).filter(Boolean).join(' ')
    const jwtChanged = insecure.includes('JWT_SECRET') ? (
      <p className="mt-1">Changing JWT_SECRET only makes OAuth clients fetch new access tokens; nobody is signed out.</p>
    ) : null
    notices.push({
      id: 'insecure-secrets',
      severity: 'failure',
      signature: insecure.join(','),
      title: 'Insecure configuration',
      body: (
        <>
          <p className="font-semibold">
            Insecure configuration: {insecure.join(' and ')} {insecure.length === 1 ? 'is' : 'are'} set
            to an example value from the repository.
          </p>
          {sessionSecret ? (
            <>
              <p className="mt-1">
                {impact} Generate real values with <code className={CODE}>openssl rand -base64 32</code>. Keep the
                old value. If any secret is saved in the database, it is sealed under the old SESSION_SECRET: set the
                new one, restart, and the server waits in maintenance mode until you run{' '}
                <code className={CODE}>server rotate-secrets --confirm</code> and give it the old value (at its
                prompt or with <code className={CODE}>--previous-secret-file</code>). Everyone is signed out.
              </p>
              <p className="mt-1">
                <a className="font-medium underline [overflow-wrap:anywhere]" href={SESSION_SECRET_STEPS_URL} target="_blank" rel="noopener noreferrer">
                  {SESSION_SECRET_STEPS_URL}
                </a>
              </p>
              {jwtChanged}
            </>
          ) : (
            <>
              <p className="mt-1">
                {impact} Generate real values with <code className={CODE}>openssl rand -base64 32</code> and restart.
              </p>
              {jwtChanged}
            </>
          )}
        </>
      ),
    })
  }
  if (unreadableSecrets.length > 0) {
    const n = unreadableSecrets.length
    const plural = (one: string, many: string, count: number) => (count === 1 ? one : many)
    const title = 'Stored secrets cannot be read'
    explain({
      id: 'secrets-at-rest-unreadable',
      severity: 'failure',
      signature: unreadableSecrets.join(','),
      title,
    }, (
      <>
        <p className="mt-1 [overflow-wrap:anywhere]">
          {n} stored {plural('secret does', 'secrets do', n)} not open with this instance&apos;s SESSION_SECRET
          (the value is damaged, was moved from another row, or was written under another key): {unreadableSecrets.map((loc, i) => (
            <span key={loc}>
              {i > 0 && ', '}
              <code className={CODE}>{loc}</code>
            </span>
          ))}
          . A webhook whose signing secret cannot be read is paused and sends nothing. A setting that cannot be
          read reads as not set, so the feature it configures is off.
        </p>
        {unreadableTOTP > 0 && (
          <p className="mt-1">
            {unreadableTOTP} authenticator-app {plural('secret', 'secrets', unreadableTOTP)} cannot be read, so{' '}
            {plural('that account', 'those accounts', unreadableTOTP)} cannot sign in with a code until an
            administrator resets {plural('its', 'their', unreadableTOTP)} sign-in factors.
          </p>
        )}
        <p className="mt-1">
          To fix it, set each listed value again (a setting in the admin settings, or a new signing secret for a
          webhook), or reset the listed accounts&apos; sign-in factors. This notice stays until the server restarts.
        </p>
      </>
    ))
  }
  if (plaintextSecrets > 0) {
    const p = plaintextSecrets
    const title = `${p} stored ${p === 1 ? 'secret was' : 'secrets were'} found in clear`
    explain({
      id: 'secrets-at-rest-plaintext',
      severity: 'config',
      signature: String(p),
      title,
    }, (
      <p className="mt-1">
        {p === 1 ? 'It was' : 'They were'} sealed when this instance started, and {p === 1 ? 'is' : 'are'} now
        stored sealed under SESSION_SECRET. Nothing needs doing.
      </p>
    ))
  }
  if (scannerDegraded) {
    explain({
      id: 'scanner-unreachable',
      severity: 'failure',
      signature: scanning.policy,
      title: 'Attachment scanner unreachable',
    }, (
      <p className="mt-1">{scanning.effect}</p>
    ))
  }
  if (storageBroken) {
    explain({
      id: 'attachment-storage',
      severity: 'failure',
      signature: storage.problem,
      title: 'Attachment uploads are disabled',
    }, (
      <p className="mt-1">
        The server cannot store new attachments: {storage.problem}. Uploads are refused until{' '}
        <code className={CODE}>ATTACHMENT_DIR</code> exists, the server can write to it and its disk has at
        least 1 GiB free (a tenth of a disk smaller than 10 GiB). Existing attachments can still be downloaded. No restart is needed once it is fixed.
      </p>
    ))
  }
  if (reopenInactive) {
    explain({
      id: 'reopen-target',
      severity: 'config',
      signature: reopenTarget?.name ?? '',
      title: 'The reopen target status is inactive',
    }, (
      <p className="mt-1">
        &quot;{reopenTarget?.name}&quot; has been deactivated, so reopened tickets are going to &quot;New&quot;
        instead. Pick an active status under System → General → Ticket lifecycle → Reopen target status.
      </p>
    ))
  }
  if (passkeysOff) {
    explain({
      id: 'passkeys',
      severity: 'config',
      signature: '',
      title: 'Passkeys are unavailable',
    }, (
      <p className="mt-1">
        A passkey is tied to a domain name, so <code className={CODE}>BASE_URL</code> must be a domain
        name (or <code className={CODE}>localhost</code>) to use them; an IP address or a single-word
        host will not work. Everything else runs normally, but anyone whose only second factor is a passkey cannot
        sign in while sign-in MFA is on, until an administrator resets their sign-in factors. If that is the last
        administrator, run{' '}
        <code className={CODE}>docker compose exec app /app/server reset-factors &lt;email&gt;</code>{' '}
        on the server. Reason: {passkeys.reason}
      </p>
    ))
  }
  // #616: roles that must use a passkey while passkeys are unavailable. The
  // requirement is paused rather than locking anyone out, so this says so: it
  // is a security control that is not being applied.
  const suspendedRoles = passkeysOff ? (passkeys.suspended_roles ?? []) : []
  if (suspendedRoles.length > 0) {
    const names = suspendedRoles.join(', ')
    explain({
      id: 'passkey-suspended',
      severity: 'config',
      signature: names,
      title: 'Passkey requirement suspended',
    }, (
      <p className="mt-1">
        Passkeys are required for {names}, but they are unavailable on this server, so the requirement is
        not being enforced: those users can sign in with an authenticator app code until{' '}
        <code className={CODE}>BASE_URL</code> is fixed.
      </p>
    ))
  }
  if (emailOff) {
    const switchedOff = !!email.switched_off
    const sendingLink = (
      <a className="font-medium underline" href="/admin/settings/email/sending">System → Email → Sending</a>
    )
    explain({
      id: 'email-off',
      severity: 'config',
      signature: `${email.source}|${switchedOff}|${email.missing.join(',')}|${email.signup_without_email}|${email.guest_submission_without_email}`,
      title: switchedOff ? 'Email sending is switched off' : 'Email is not set up',
    }, (
      <p className="mt-1">
        {switchedOff && <>No email is sent. Switch it on under {sendingLink}.</>}
        {!switchedOff && email.source === 'environment' && (
          <>
            No email can be sent: {email.missing.join(' and ')} {email.missing.length === 1 ? 'is' : 'are'} not set in{' '}
            <code className={CODE}>docker/.env</code>. Set{' '}
            {email.missing.length === 1 ? 'it' : 'both'}, then restart the server.
          </>
        )}
        {!switchedOff && email.source !== 'environment' && (
          <>No email can be sent: no mail server is set up. Set one up under {sendingLink}.</>
        )}
        {email.signup_without_email && ' Self-service signup is on, so nobody can finish signing up.'}
        {email.guest_submission_without_email && ' Guest submission is on, so guests get no link to their ticket.'}
      </p>
    ))
  }
  if (emailFailing) {
    explain({
      id: 'email-failing',
      severity: 'failure',
      signature: String(email.failing_count),
      title: 'Email is not being delivered',
    }, (
      <p className="mt-1">
        {email.failing_count} {email.failing_count === 1 ? 'message has' : 'messages have'} failed or are being
        retried. Latest error: {email.last_error}
        {(email.failed_count ?? 0) > 0 && ' Send them again under System, Email.'}
      </p>
    ))
  }
  // #158: an edited template that no longer works fails the mail that uses it,
  // so each is its own red notice. The signature carries when it was saved: a
  // template saved broken again shows even after a Hide.
  for (const t of email?.broken_templates ?? []) {
    // The header and footer wrap every mail, so a broken one stops all of it.
    const everyMail = t.name === '_header' || t.name === '_footer'
    const title = `Email template "${t.label}" is broken: ${
      everyMail ? 'no email is being sent until it is fixed or reverted' : 'this mail is not being sent'
    }`
    notices.push({
      id: `email-template-broken:${t.name}`,
      severity: 'failure',
      signature: `${t.name}|${t.updated_at}`,
      title,
      body: <BrokenTemplateNotice template={t} title={title} onReverted={() => void refetch()} />,
    })
  }
  if (samlCert) {
    const on = new Date(samlCert.expires_at).toLocaleDateString()
    const title = samlCert.expired
      ? 'The SAML sign-in certificate has expired'
      : `The SAML sign-in certificate expires on ${on}`
    explain({
      id: 'saml-idp-certificate',
      severity: samlCert.expired ? 'failure' : 'config',
      signature: samlCert.expires_at,
      title,
    }, (
      <p className="mt-1">
        {samlCert.expired
          ? `Your identity provider's signing certificate expired on ${on}, so SAML sign-in is failing. `
          : 'When it expires, SAML sign-in will stop working. '}
        If your identity provider offers a metadata URL, switch to it under System → Authentication → SAML: it is re-read every
        hour, so a new certificate arrives by itself. If you pasted the metadata, download the current metadata
        from your identity provider and paste it again.
      </p>
    ))
  }
  if (oidcIssuerHTTP) {
    const title = 'The OIDC issuer URL is not https'
    explain({
      id: 'oidc-issuer-http',
      severity: 'config',
      signature: oidcIssuerHTTP.problem,
      title,
    }, (
      <p className="mt-1">
        Sign-in still works, but the discovery document, the client secret and the sign-in code travel
        in the clear, and anyone on that path can change where they go. Switch to the https address of
        your identity provider under System → Authentication → OIDC.
      </p>
    ))
  }
  if (oidcRedirect) {
    const title = 'The OIDC redirect URL is not this instance\'s address'
    notices.push({
      id: 'oidc-redirect-url',
      severity: 'config',
      signature: `${oidcRedirect.stored}|${oidcRedirect.expected}`,
      title,
      body: <OIDCRedirectNotice title={title} stored={oidcRedirect.stored} expected={oidcRedirect.expected} onCleared={() => void refetch()} />,
    })
  }
  if (samlRefresh) {
    const title =
      samlRefresh.problem === 'http_url'
        ? 'SAML metadata is not refreshed automatically'
        : samlRefresh.problem === 'entity_id_changed'
          ? 'The SAML identity provider entity ID changed'
          : samlRefresh.problem === 'metadata_invalid'
            ? 'The SAML metadata could not be used'
            : 'The identity provider published a new signing certificate'
    explain({
      id: `saml-metadata-refresh:${samlRefresh.problem}`,
      severity: samlRefresh.problem === 'http_url' ? 'config' : 'failure',
      signature: samlRefresh.problem,
      title,
    }, (
      <>
        <p className="mt-1">
          {samlRefresh.problem === 'http_url' &&
            'The metadata URL is not https, and an unattended refresh of what the server trusts to sign people in must not travel in the clear, so it is never fetched again after you save it. Switch to an https URL, or paste the metadata.'}
          {samlRefresh.problem === 'entity_id_changed' &&
            'The metadata at your metadata URL now names a different identity provider (entity ID) than the one in use. It was not applied and SAML sign-in continues on the saved configuration. If you expected this, re-save the SAML settings under System → Authentication → SAML to accept it.'}
          {samlRefresh.problem === 'metadata_invalid' &&
            'The metadata at your metadata URL has a signing certificate that cannot be read, or none, so signing in with it would fail. It was not applied and SAML sign-in continues on the saved configuration. Ask your identity provider to fix its metadata.'}
          {samlRefresh.problem === 'new_certificate' &&
            'The identity provider published a new signing certificate. Re-save the SAML settings to trust it. Until then nothing from the refresh is applied and SAML sign-in continues on the saved configuration. Compare the fingerprint and expiry below with what your identity provider shows; if they do not match, treat the metadata URL as compromised.'}
        </p>
        {samlRefresh.new_certificates?.map((c) => (
          <p key={c.sha256} className="mt-1 [overflow-wrap:anywhere]">
            SHA-256 <code className={CODE}>{c.sha256}</code>, expires {new Date(c.expires_at).toLocaleDateString()}
          </p>
        ))}
      </>
    ))
  }
  if (samlRequired) {
    const title = 'Staff and users cannot sign in: SAML is required but is not working'
    // Both causes are in the sentence, because the server cannot tell which one
    // a metadata URL that did not answer was. The retry is the hourly refresh.
    const cause =
      samlRequired.reason === 'incomplete'
        ? "the identity provider's metadata, the certificate or the private key is missing."
        : "SAML could not be loaded: the identity provider's metadata could not be fetched or was refused, or the certificate and private key do not work together. The server tries again every hour, and saving the SAML configuration tries again now."
    explain({
      id: 'saml-required-not-loaded',
      severity: 'failure',
      signature: samlRequired.reason,
      title,
    }, (
      <p className="mt-1">
        &quot;Require SAML for staff and users&quot; is on, so staff and users can sign in only with SAML, but {cause}{' '}
        Until that is fixed their password sign-in is refused and the login page has no SAML button. Administrators
        can still sign in with a password.{' '}
        <a className="font-medium underline" href="/admin/settings/authentication/saml">
          Open System → Authentication → SAML
        </a>{' '}
        to fix it, or turn off &quot;Require SAML for staff and users&quot; there. This goes away by itself once SAML
        is loaded or the switch is off.
      </p>
    ))
  }
  if (data?.saml_requests_unsigned) {
    explain({
      id: 'saml-requests-unsigned',
      severity: 'failure',
      signature: '',
      title: 'SAML is insecure: sign-in requests are not signed',
    }, (
      <p className="mt-1">
        Your identity provider cannot check that a sign-in request came from this server unchanged, so SAML cannot be
        used to confirm it&apos;s you. Give the provider this server&apos;s certificate, then turn on &quot;Sign sign-in
        requests&quot; under{' '}
        <a className="font-medium underline" href="/admin/settings/authentication/saml">
          System → Authentication → SAML
        </a>
        , then have the provider refuse unsigned requests and confirm that on the same page. The upgrade notes have
        the steps.
      </p>
    ))
  }
  if (data?.saml_signed_unconfirmed) {
    explain({
      id: 'saml-signed-unconfirmed',
      severity: 'failure',
      signature: '',
      title: 'SAML is insecure: confirm that your identity provider requires signed requests',
    }, (
      <p className="mt-1">
        Until then SAML cannot be used to confirm it&apos;s you. Set your identity provider to refuse unsigned sign-in
        requests, then confirm it under{' '}
        <a className="font-medium underline" href="/admin/settings/authentication/saml">
          System → Authentication → SAML
        </a>
        .
      </p>
    ))
  }
  if (blindClients.length > 0) {
    explain({
      id: 'oauth-blind-clients',
      severity: 'config',
      signature: blindClients.join(','),
      title: `${blindClients.length === 1 ? 'An OAuth client sees' : 'OAuth clients see'} no tickets`,
    }, (
      <p className="mt-1">
        Ticket scope is on, and {blindClients.join(', ')}{' '}
        {blindClients.length === 1 ? 'acts as a service user' : 'act as service users'} in no group.{' '}
        <a className="font-medium underline" href="/admin/oauth-clients">
          Open OAuth clients
        </a>{' '}
        to add {blindClients.length === 1 ? 'it' : 'each'} to a group, or disable{' '}
        {blindClients.length === 1 ? 'it' : 'them'}. This stays until you do.
      </p>
    ))
  }
  if (refusedOrigins.length > 0) {
    const title = 'Requests from other addresses were refused'
    explain({
      id: 'origin-refused',
      severity: 'config',
      signature: refusedOrigins.map((o) => `${o.kind}:${o.received}:${o.count}`).join(','),
      title,
    }, (
      <>
        <p className="mt-1">
          Someone could not sign in, or use the help desk, from an address that is not{' '}
          <code className={CODE}>BASE_URL</code>. If one of these is the address people use, set{' '}
          <code className={CODE}>BASE_URL</code> to it.
        </p>
        <ul className="mt-1 list-disc space-y-1 pl-5">
          {refusedOrigins.map((o) => (
            <li key={`${o.kind}:${o.received}`} className="[overflow-wrap:anywhere]">
              {o.kind === 'fetch_site' ? (
                <>{fetchSiteWords(o.received)} requests with no Origin header were refused</>
              ) : (
                <>Sign-in attempts from <code className={CODE}>{visible(o.received)}</code> were refused because it is not BASE_URL</>
              )}
              {' '}({o.count} {o.count === 1 ? 'time' : 'times'}, last {fmtWhen(o.last)}).
            </li>
          ))}
        </ul>
        <p className="mt-1 text-xs">
          A sample: at most five values from the last 24 hours, counted since the server started. What was received is
          shown as sent, not verified.
        </p>
      </>
    ))
  }
  if (shortSecrets.length > 0) {
    const hosts = shortSecrets.map((w) => visible(w.host)).join(', ')
    const one = shortSecrets.length === 1
    const title = `${one ? 'A webhook uses' : 'Webhooks use'} a short signing secret`
    explain({
      id: 'webhook-short-secret',
      severity: 'config',
      signature: shortSecrets.map((w) => w.id).join(','),
      title,
    }, (
      <p className="mt-1 [overflow-wrap:anywhere]">
        {one ? 'Webhook' : 'Webhooks'} to {hosts} {one ? 'uses' : 'use'} a signing secret shorter than 16 characters.{' '}
        <a className="font-medium underline" href="/admin/webhooks">
          Open Webhooks
        </a>{' '}
        to set a longer one. It keeps working until you do.
      </p>
    ))
  }
  if (connectionsNeedHTTPS) {
    const title = 'AI assistant connections are on, but BASE_URL cannot be used'
    explain({
      id: 'mcp-connections-need-https',
      severity: 'failure',
      signature: '',
      title,
    }, (
      <p className="mt-1">
        An app is told to connect to the address in <code className={CODE}>BASE_URL</code>, which must be https (or
        localhost, for development) with no path. It is not, so assistants cannot connect, and the connections
        already made are refused until it is fixed. Set <code className={CODE}>BASE_URL</code> in{' '}
        <code className={CODE}>docker/.env</code> and restart the server, or{' '}
        <a className="font-medium underline" href="/admin/settings/authentication/mcp">
          turn connections off under System → Authentication → AI / MCP
        </a>
        .
      </p>
    ))
  }
  if (proxiesUnset) {
    const title = 'Connection requests all look like they come from one address'
    explain({
      id: 'trusted-proxies-unset',
      severity: 'config',
      signature: '',
      title,
    }, (
      <p className="mt-1">
        Sign-in requests are arriving from a private address, and{' '}
        <code className={CODE}>TRUSTED_PROXIES</code> is not set. Behind a reverse proxy that makes every visitor look
        like the proxy, so the limits on registering, signing in and refreshing count everyone together: one
        anonymous caller can use up the budget for all. Set <code className={CODE}>TRUSTED_PROXIES</code> to the
        proxy&apos;s address in <code className={CODE}>docker/.env</code> and restart the server.
      </p>
    ))
  }
  if (staleOff) {
    explain({
      id: 'scanning-off-by-default',
      severity: 'config',
      signature: '',
      title: 'Attachments are not being scanned',
    }, (
      <p className="mt-1">
        To turn scanning back on, add <code className={CODE}>COMPOSE_PROFILES=antivirus</code> and{' '}
        <code className={CODE}>CLAMAV_ADDR=tcp://clamav:3310</code> to{' '}
        <code className={CODE}>docker/.env</code>, run <code className={CODE}>docker compose up -d</code>, then
        confirm the scanner address under System → File Attachments. To keep scanning off, choose
        &quot;Do not scan&quot; there.
      </p>
    ))
  }

  return <ServerNoticeBar notices={notices} onOpen={() => void refetch()} />
}

// Revert is one click and asks nothing: the edited text stays in the audit log.
function BrokenTemplateNotice({ template, title, onReverted }: { template: BrokenEmailTemplate; title: string; onReverted: () => void }) {
  const revert = useMutation({
    mutationFn: () => revertEmailTemplate(template.name),
    onSuccess: onReverted,
  })
  return (
    <>
      <p className="font-semibold">{title}</p>
      <p className="mt-1 [overflow-wrap:anywhere]">
        Your edited version does not work with this release: {template.reason}. Mail that uses it fails until you fix
        or revert it, and a person may miss a link they needed.
      </p>
      <p className="mt-2 flex flex-wrap items-center gap-3">
        <button
          type="button"
          className="min-h-[44px] rounded-md border border-danger-border bg-card px-3 text-sm font-medium text-danger-fg-strong hover:bg-danger-soft disabled:opacity-50"
          disabled={revert.isPending}
          onClick={() => revert.mutate()}
        >
          Revert to default
        </button>
        <a className="font-medium underline" href={`/admin/settings/email/templates?t=${encodeURIComponent(template.name)}`}>
          Edit
        </a>
      </p>
      {revert.error && <p className="mt-1">Could not revert: {extractError(revert.error)}</p>}
    </>
  )
}

// Registering the new address at the identity provider changes nothing while the
// stored one is still what sign-in sends. Clearing the stored one makes it the
// address this instance gives, which is what the administrator then registers.
// One click and no confirmation: the setting is blank again, as it was by default.
function OIDCRedirectNotice({ title, stored, expected, onCleared }: { title: string; stored: string; expected: string; onCleared: () => void }) {
  const clear = useMutation({
    mutationFn: () => updateSettings({ oidc_redirect_url: '' }),
    onSuccess: onCleared,
  })
  return (
    <>
      <p className="font-semibold">{title}</p>
      <p className="mt-1 [overflow-wrap:anywhere]">
        A redirect URL was saved with the OIDC settings: <code className={CODE}>{stored}</code>. Sign-in sends people
        back to it. This instance&apos;s address gives <code className={CODE}>{expected}</code>. If the instance moved,
        use this instance&apos;s address, then register <code className={CODE}>{expected}</code> at your identity
        provider.
      </p>
      <p className="mt-2 flex flex-wrap items-center gap-3">
        <button
          type="button"
          className="min-h-[44px] rounded-md border border-warning-border bg-card px-3 text-sm font-medium hover:bg-warning-soft disabled:opacity-50"
          disabled={clear.isPending}
          onClick={() => clear.mutate()}
        >
          Use this instance&apos;s address
        </button>
      </p>
      {clear.error && <p className="mt-1">Could not clear it: {extractError(clear.error)}</p>}
    </>
  )
}

// What a stranger sent is shown as text, and a character that reorders or hides
// text is shown as its code instead of being obeyed: bidirectional controls,
// zero-width characters and the other format controls.
// eslint-disable-next-line no-control-regex
const INVISIBLE = /[\u0000-\u001f\u007f-\u009f\u00ad\u061c\u180e\u200b-\u200f\u2028-\u202e\u2060-\u206f\ufeff]/g
function visible(s: string): string {
  return s.replace(INVISIBLE, (c) => `\\u${c.charCodeAt(0).toString(16).toUpperCase().padStart(4, '0')}`)
}

function fetchSiteWords(v: string): string {
  if (v === 'cross-site') return 'Cross-site'
  if (v === 'same-site') return 'Same-site'
  return visible(v)
}

function fmtWhen(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? 'recently' : d.toLocaleString()
}

const CODE = 'rounded bg-code px-1 py-0.5 font-mono text-xs [overflow-wrap:anywhere]'
