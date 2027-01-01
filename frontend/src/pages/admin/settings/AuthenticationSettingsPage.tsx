import { useState } from 'react'
import { SaveBar } from '@/pages/admin/settings/primitives'
import { SettingsPageShell } from '@/pages/admin/settings/SettingsPageShell'
import type { SettingsTab } from '@/pages/admin/settings/SettingsTabs'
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

// System -> Authentication (#674, #885). One address per tab, all with the same
// title, description and tab bar. Each tab is its own page with its own draft,
// so leaving one with unsaved edits asks first.
const TITLE = 'Authentication'
const DESCRIPTION = 'How people sign in, who may create API keys, and whether AI assistants may connect.'
const TABS: SettingsTab[] = [
  { label: 'General', to: '/admin/settings/authentication' },
  { label: 'SAML', to: '/admin/settings/authentication/saml' },
  { label: 'OIDC', to: '/admin/settings/authentication/oidc' },
  { label: 'API', to: '/admin/settings/authentication/api' },
  { label: 'AI / MCP', to: '/admin/settings/authentication/mcp' },
  { label: 'Connected Apps', to: '/admin/settings/authentication/connected-apps' },
]

// General: the address that was the whole page before the tabs.
export function AuthenticationSettingsPage() {
  const draft = useSettingsDraft()
  const guard = useLeaveGuard(draft)
  return (
    <SettingsPageShell title={TITLE} description={DESCRIPTION} tabs={TABS} draft={draft}>
      <div className="space-y-6">
        <AllowedDomainsSection draft={draft} />
        <MFASection draft={draft} />
        <PasswordsSection draft={draft} />
        <TrustedNetworksSection draft={draft} />
        <RegistrationSection draft={draft} />
        <SaveBar onSave={draft.save} isPending={draft.isPending} error={draft.error} saved={draft.saved} />
      </div>
      {guard}
    </SettingsPageShell>
  )
}

// The SAML and OIDC forms keep their own state, so each page asks the leave
// guard about that too (onUnsavedChange).
export function SAMLSettingsPage() {
  const draft = useSettingsDraft()
  const [formUnsaved, setFormUnsaved] = useState(false)
  const guard = useLeaveGuard({ dirty: draft.dirty || formUnsaved })
  return (
    <SettingsPageShell title={TITLE} description={DESCRIPTION} tabs={TABS} draft={draft}>
      <div className="space-y-6">
        <SAMLSettingsSection draft={draft} onUnsavedChange={setFormUnsaved} />
        <SaveBar onSave={draft.save} isPending={draft.isPending} error={draft.error} saved={draft.saved} />
      </div>
      {guard}
    </SettingsPageShell>
  )
}

export function OIDCSettingsPage() {
  const draft = useSettingsDraft()
  const [formUnsaved, setFormUnsaved] = useState(false)
  const guard = useLeaveGuard({ dirty: draft.dirty || formUnsaved })
  return (
    <SettingsPageShell title={TITLE} description={DESCRIPTION} tabs={TABS} draft={draft}>
      <div className="space-y-6">
        <OIDCSettingsSection draft={draft} onUnsavedChange={setFormUnsaved} />
        <SaveBar onSave={draft.save} isPending={draft.isPending} error={draft.error} saved={draft.saved} />
      </div>
      {guard}
    </SettingsPageShell>
  )
}

export function APISettingsPage() {
  const draft = useSettingsDraft()
  const guard = useLeaveGuard(draft)
  return (
    <SettingsPageShell title={TITLE} description={DESCRIPTION} tabs={TABS} draft={draft}>
      <div className="space-y-6">
        <APIKeysSettingsSection draft={draft} />
        <SaveBar onSave={draft.save} isPending={draft.isPending} error={draft.error} saved={draft.saved} />
      </div>
      {guard}
    </SettingsPageShell>
  )
}

export function MCPSettingsPage() {
  const draft = useSettingsDraft()
  const guard = useLeaveGuard(draft)
  const switchOff = useConnectionsSwitchOff(draft)
  return (
    <SettingsPageShell title={TITLE} description={DESCRIPTION} tabs={TABS} draft={draft}>
      <div className="space-y-6">
        <MCPSection draft={draft} />
        <MCPConnectionsSection draft={draft} />
        <SaveBar onSave={() => void switchOff.save()} isPending={draft.isPending} error={draft.error} saved={draft.saved} />
      </div>
      {switchOff.dialog}
      {guard}
    </SettingsPageShell>
  )
}

// No draft and no Save: each row acts on its own.
export function ConnectedAppsPage() {
  return (
    <SettingsPageShell title={TITLE} description={DESCRIPTION} tabs={TABS}>
      <div className="space-y-6">
        <ConnectedAppsOrgSection />
      </div>
    </SettingsPageShell>
  )
}
