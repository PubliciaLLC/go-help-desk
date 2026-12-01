// What a key cannot do, whatever scopes it is given (UXP-11).
//
// These are narrowings by credential type, so no scope lifts them, and the
// person minting a key should read them before choosing scopes. The list is
// DESIGN's ("API hardening", key lifecycle); a new one is added there first.
// Shown under every key-creation form: the Account page and the admin API keys
// page.

const LIMITS: React.ReactNode[] = [
  'sign in',
  'change a password, a second factor or a passkey',
  'create keys, OAuth clients or webhooks',
  'change any setting or the sign-in providers',
  'create or change users, group membership or group scopes',
  'follow tickets or choose followers',
  <>look people up (<code className="font-mono text-xs">/users/lookup</code>)</>,
  'delete OAuth clients',
  "re-check a file's reputation",
]

export function KeyLimits() {
  return (
    <div className="rounded-md border bg-subtle p-3">
      <h3 className="text-sm font-semibold text-fg-soft">What a key can&apos;t do</h3>
      <p className="mt-1 text-xs text-fg-faint">
        Whatever permissions it has, a key cannot:
      </p>
      <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs text-fg-muted">
        {LIMITS.map((l, i) => <li key={i}>{l}</li>)}
      </ul>
    </div>
  )
}
