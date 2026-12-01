import { Section } from '@/components/admin/Section'
import { SettingRow, Toggle } from '@/pages/admin/settings/primitives'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

// mcp_enabled is on until it is saved off, so a help desk that has never saved
// it reads on here as it does on the server: the dump has no row for it then.
export function MCPSection({ draft }: { draft: SettingsDraft }) {
  const { bool, setBool, has } = draft
  return (
    <Section title="AI assistants (MCP)">
      <SettingRow
        label="AI assistants may use this help desk"
        settingKey="mcp_enabled"
        description="Lets AI assistants and other MCP clients use this help desk at /mcp, with the same access as the person or key they sign in with. Off: every MCP request is answered 404. Turning it off revokes nothing."
      >
        <Toggle
          label="AI assistants may use this help desk"
          checked={has('mcp_enabled') ? bool('mcp_enabled') : true}
          onChange={(v) => setBool('mcp_enabled', v)}
        />
      </SettingRow>
    </Section>
  )
}
