import { useQuery } from '@tanstack/react-query'
import { getPostUpgrade } from '@/api/admin'
import { Section } from '@/components/admin/Section'
import { SettingRow, Toggle } from '@/pages/admin/settings/primitives'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

export function MFASection({ draft }: { draft: SettingsDraft }) {
  const { bool, setBool, strArr, toggleStrArr } = draft
  // How many people hold a second step, by role (S1). Information, and the
  // warning under the toggle while it is drafted off. An answer without the
  // split counts as nobody holding one.
  const holders = useQuery({ queryKey: ['admin', 'post-upgrade'], queryFn: getPostUpgrade, retry: false })
  const admin = holders.data?.factor_holders?.admin ?? 0
  const staff = holders.data?.factor_holders?.staff ?? 0
  const requesters = holders.data?.factor_holders?.user ?? 0
  const total = admin + staff + requesters
  return (
    <Section title="Multi-factor authentication">
      <SettingRow
        label="Enable MFA"
        settingKey="mfa_enabled"
        description="Ask for a second step at sign-in. On: people who have set up an authenticator app or a passkey are asked for it each time they sign in with a password, and the roles you tick below must set one up. Off: nobody is asked, including people who have set one up. Their factors are kept and asked for again when you turn this back on."
      >
        <Toggle checked={bool('mfa_enabled')} onChange={(v) => setBool('mfa_enabled', v)} />
      </SettingRow>
      {!bool('mfa_enabled') && total > 0 && (
        <div role="note" className="rounded-md border border-warning-border bg-warning-soft px-4 py-3 text-sm text-warning-fg-strong">
          <p>
            {total} {total === 1 ? 'person has' : 'people have'} set up an authenticator app or a passkey. While this is
            off they are not asked for it when they sign in.
          </p>
          <p className="mt-1 text-xs" title={`Administrators ${admin}, staff ${staff}, requesters ${requesters}`}>
            Administrators {admin}, staff {staff}, requesters {requesters}
          </p>
        </div>
      )}
      {bool('mfa_enabled') && (
        <SettingRow
          label="Require MFA for roles"
          settingKey="mfa_enforced_roles"
          description="Users in the selected roles must enroll in MFA to sign in. Unenrolled users are forced through setup on their next login; leave all unchecked to keep MFA opt-in."
        >
          <div className="flex gap-4">
            {(['admin', 'staff', 'user'] as const).map((r) => {
              // A role that must use a passkey is MFA-enforced by
              // implication (#616). Shown checked and dimmed; the stored
              // list is not touched, so unticking the passkey requirement
              // gives the role back whatever it was set to before.
              const viaPasskey = strArr('passkey_required_roles').includes(r)
              return (
                <label
                  key={r}
                  className={`flex items-center gap-1.5 select-none ${viaPasskey ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'}`}
                  title={viaPasskey ? 'Required because this role must use a passkey' : undefined}
                >
                  <input
                    type="checkbox"
                    className="h-4 w-4 rounded border-border-strong text-primary focus:ring-ring"
                    checked={viaPasskey || strArr('mfa_enforced_roles').includes(r)}
                    disabled={viaPasskey}
                    onChange={(e) => toggleStrArr('mfa_enforced_roles', r, e.target.checked)}
                  />
                  <span className="text-sm capitalize text-fg-soft">{r}</span>
                </label>
              )
            })}
          </div>
        </SettingRow>
      )}
      {bool('mfa_enabled') && (
        <SettingRow
          label="Require passkeys for roles"
          settingKey="passkey_required_roles"
          description="Users in the selected roles must finish every sign-in with a passkey. An authenticator app code still proves a factor, but is not enough on its own: a user with no passkey registers one right after signing in, and a single sign-on user is let in only when the identity provider reports a passkey sign-in (Microsoft Entra reports it; other providers are not recognised and ask for the passkey here). Applies at each person's next sign-in; sessions already open are not ended. These roles are also required to use MFA. While passkeys are unavailable on this server (BASE_URL) the requirement is paused and authenticator codes are accepted."
        >
          <div className="flex gap-4">
            {(['admin', 'staff', 'user'] as const).map((r) => (
              <label key={r} className="flex items-center gap-1.5 cursor-pointer select-none">
                <input
                  type="checkbox"
                  className="h-4 w-4 rounded border-border-strong text-primary focus:ring-ring"
                  aria-label={`Require passkeys for ${r}`}
                  checked={strArr('passkey_required_roles').includes(r)}
                  onChange={(e) => toggleStrArr('passkey_required_roles', r, e.target.checked)}
                />
                <span className="text-sm capitalize text-fg-soft">{r}</span>
              </label>
            ))}
          </div>
        </SettingRow>
      )}
    </Section>
  )
}
