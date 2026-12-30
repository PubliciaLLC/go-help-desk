import { Section } from '@/components/admin/Section'
import { SettingRow, Toggle } from '@/pages/admin/settings/primitives'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmailStatusNote } from '@/pages/admin/settings/primitives'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

export function RegistrationSection({ draft }: { draft: SettingsDraft }) {
  const { bool, setBool, strArr } = draft
  const [confirmOpenReg, setConfirmOpenReg] = useState(false)
  // The list itself is AllowedDomainsSection, on the same page, above this one.
  const domainsLocked = strArr('allowed_email_domains').length > 0
  return (
    <Section title="Registration">
      <SettingRow
        label="Allow self-service signup"
        settingKey="self_signup_enabled"
        description="Let users create their own accounts without an admin invitation. Requires email verification."
      >
        <Toggle checked={bool('self_signup_enabled')} onChange={(v) => setBool('self_signup_enabled', v)} />
      </SettingRow>
      <EmailStatusNote on={bool('self_signup_enabled')} />
      {bool('self_signup_enabled') && (
        <>
          <SettingRow
            label="Allow open registration"
            settingKey="open_registration_enabled"
            description={
              domainsLocked
                ? 'Clear Allowed email domains above to enable open registration.'
                : 'Anyone can sign up regardless of email domain.'
            }
          >
            <Toggle
              checked={bool('open_registration_enabled')}
              onChange={(v) => {
                if (!v) { setBool('open_registration_enabled', false); return }
                setConfirmOpenReg(true)
              }}
            />
          </SettingRow>
          <ConfirmDialog
            open={confirmOpenReg}
            onOpenChange={setConfirmOpenReg}
            title="Allow open registration?"
            description="Anyone with any email address will be able to create an account on this instance. Make sure this is intentional."
            confirmLabel="Enable open registration"
            onConfirm={() => { setBool('open_registration_enabled', true); setConfirmOpenReg(false) }}
          />
        </>
      )}
    </Section>
  )
}
