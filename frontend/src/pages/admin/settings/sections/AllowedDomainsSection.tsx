import { Section } from '@/components/admin/Section'
import { StepUpLock } from '@/pages/admin/settings/primitives'
import { useEffect, useState } from 'react'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

// Shown whether self-service sign-up is on or off: the list also gates SAML and
// OIDC sign-in, so it cannot live under the sign-up switch.
export function AllowedDomainsSection({ draft }: { draft: SettingsDraft }) {
  const { strArr, setStrArr } = draft
  const domainsFromParent = strArr('allowed_email_domains').join('\n')
  const [domainsText, setDomainsText] = useState(domainsFromParent)
  useEffect(() => { setDomainsText(domainsFromParent) }, [domainsFromParent])
  // The server refuses on a stored value that is not a list of text, and the box
  // alone cannot save over it: an unreadable value can look like the empty list.
  const stored = draft.stored?.allowed_email_domains
  const unreadable = stored !== undefined && !(Array.isArray(stored) && stored.every((d) => typeof d === 'string'))

  return (
    <Section title="Allowed email domains">
      <div className="px-5 py-4 space-y-2">
        <div className="flex items-center gap-1.5 text-sm font-medium text-fg">Domains <StepUpLock settingKey="allowed_email_domains" /></div>
        <div className="text-sm text-fg-faint">
          Who may register when self-service sign-up is on, and who may sign in through SAML or OIDC. One domain per line (e.g. <span className="font-mono">company.com</span>). Leave it empty to allow any address (for self-service sign-up, open registration must also be on). Administrators marked exempt on their user page are not limited by this list.
        </div>
        {unreadable && (
          <div role="alert" className="text-sm text-danger-fg">
            The stored list cannot be read, so sign-up and single sign-on are refused until it is saved again.{' '}
            <button type="button" className="underline" onClick={() => setStrArr('allowed_email_domains', domainsText.split('\n').map((s) => s.trim()).filter(Boolean))}>
              Use the list shown below
            </button>, then save.
          </div>
        )}
        <textarea
          aria-label="Allowed email domains"
          rows={3}
          className="w-full max-w-xs rounded border border-border-strong bg-background p-2 font-mono text-sm"
          placeholder={'company.com\nexample.org'}
          value={domainsText}
          onChange={(e) => setDomainsText(e.target.value)}
          onBlur={() => {
            // Write only a change. A stored comma list parses to the same
            // domains, and an array written over it would mark the page
            // dirty with no edit.
            const next = domainsText.split('\n').map((s) => s.trim()).filter(Boolean)
            if (JSON.stringify(next) !== JSON.stringify(strArr('allowed_email_domains'))) {
              setStrArr('allowed_email_domains', next)
            }
          }}
        />
      </div>
    </Section>
  )
}
