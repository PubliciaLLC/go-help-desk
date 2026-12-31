import { SaveBar } from '@/pages/admin/settings/primitives'
import { SettingsPageShell } from '@/pages/admin/settings/SettingsPageShell'
import { useLeaveGuard } from '@/pages/admin/settings/useLeaveGuard'
import { useSettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { SAMLSettingsSection } from '@/pages/admin/settings/sections/SAMLSettingsSection'
import { OIDCSettingsSection } from '@/pages/admin/settings/sections/OIDCSettingsSection'
import { MFASection } from '@/pages/admin/settings/sections/MFASection'
import { PasswordsSection } from '@/pages/admin/settings/sections/PasswordsSection'
import { APIKeysSettingsSection } from '@/pages/admin/settings/sections/APIKeysSettingsSection'
import { AllowedDomainsSection } from '@/pages/admin/settings/sections/AllowedDomainsSection'
import { TrustedNetworksSection } from '@/pages/admin/settings/sections/TrustedNetworksSection'
import { RegistrationSection } from '@/pages/admin/settings/sections/RegistrationSection'
import { MCPSection } from '@/pages/admin/settings/sections/MCPSection'
import { MCPConnectionsSection } from '@/pages/admin/settings/sections/MCPConnectionsSection'
import { ConnectedAppsOrgSection } from '@/pages/admin/settings/sections/ConnectedAppsOrgSection'
import { useConnectionsSwitchOff } from '@/pages/admin/settings/ConnectionsSwitchOff'

// System -> Authentication (#674).
export function AuthenticationSettingsPage() {
  const draft = useSettingsDraft()
  const guard = useLeaveGuard(draft)
  const switchOff = useConnectionsSwitchOff(draft)
  return (
    <SettingsPageShell
      title="Authentication"
      description="How people sign in, who may create API keys, and whether AI assistants may connect."
      draft={draft}
    >
      <div className="space-y-6">
        <SAMLSettingsSection draft={draft} />
        <OIDCSettingsSection draft={draft} />
        <AllowedDomainsSection draft={draft} />
        <MFASection draft={draft} />
        <PasswordsSection draft={draft} />
        <TrustedNetworksSection draft={draft} />
        <APIKeysSettingsSection draft={draft} />
        <RegistrationSection draft={draft} />
        <MCPSection draft={draft} />
        <MCPConnectionsSection draft={draft} />
        <ConnectedAppsOrgSection />
        <SaveBar onSave={() => void switchOff.save()} isPending={draft.isPending} error={draft.error} saved={draft.saved} />
      </div>
      {switchOff.dialog}
      {guard}
    </SettingsPageShell>
  )
}
