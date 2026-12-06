import { useQuery } from '@tanstack/react-query'
import { getPostUpgrade } from '@/api/admin'
import { Section } from '@/components/admin/Section'
import { SettingRow, Toggle } from '@/pages/admin/settings/primitives'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

export function MFASection({ draft }: { draft: SettingsDraft }) {
  const { bool, setBool, strArr, toggleStrArr } = draft
  // How many people hold a second step, by role (S1). Information: a holder is
  // asked at every password sign-in whatever the toggle says (World B), and the
  // turning-off line warns while the stored value is on and the draft is off. An answer without the
  // split counts as nobody holding one.
  const holders = useQuery({ queryKey: ['admin', 'post-upgrade'], queryFn: getPostUpgrade, retry: false })
  const admin = holders.data?.factor_holders?.admin ?? 0
  const staff = holders.data?.factor_holders?.staff ?? 0
  const requesters = holders.data?.factor_holders?.user ?? 0
  const total = admin + staff + requesters
  // The stored value, not the draft: the turning-off line says what turning it off will do.
  const storedOn = draft.stored?.mfa_enabled === true
  return (
    <Section title="Multi-factor authentication">
      <SettingRow
        label="Require a second step"
        settingKey="mfa_enabled"
        description="People who set up an authenticator app or a passkey are always asked for it when they sign in with a password. Turn this on to make the roles you tick below set one up before they can sign in. Single sign-on is not affected."
      >
        <Toggle checked={bool('mfa_enabled')} onChange={(v) => setBool('mfa_enabled', v)} />
      </SettingRow>
      {total > 0 && (
        <div className="px-4 py-3 text-sm text-fg-soft">
          <p>
            {total} {total === 1 ? 'person has' : 'people have'} set up an authenticator app or a passkey. They are asked
            for it at every password sign-in, whether this is on or off.
          </p>
          <p className="mt-1 text-xs" title={`Administrators ${admin}, staff ${staff}, requesters ${requesters}`}>
            Administrators {admin}, staff {staff}, requesters {requesters}
          </p>
        </div>
      )}
      {storedOn && !bool('mfa_enabled') && (
        <div role="note" className="rounded-md border border-warning-border bg-warning-soft px-4 py-3 text-sm text-warning-fg-strong">
          Turning this off: people who have not set up a second step will no longer be made to. People who have one are
          still asked for it.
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
