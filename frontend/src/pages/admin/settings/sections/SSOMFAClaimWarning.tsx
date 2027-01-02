// One warning for the SAML and the OIDC sections (#538). Both identity-provider
// signals for "MFA ran" are taken on trust: the provider is believed whenever it
// says so. A provider set up to say so every time, which a hard-coded claim
// mapper or a fixed authentication-context setting does, makes every sign-in
// count, password-only ones included.
export function SSOMFAClaimWarning() {
  return (
    <p className="max-w-2xl text-xs text-fg-faint">
      Never configure your identity provider to send an MFA claim unconditionally. A fixed attribute mapper, or a
      fixed authentication context, makes every sign-in count as multi-factor, password-only ones too, and a
      sign-in that counts can add or replace a sign-in factor on the account. Send the claim only when a second
      factor was really used.
    </p>
  )
}
