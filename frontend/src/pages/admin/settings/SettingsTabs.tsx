import { LinkTabs, type LinkTab } from '@/components/LinkTabs'

export type SettingsTab = LinkTab

/**
 * The tab bar of a settings page that has more than one address (#674): the
 * shared link tabs, current on an exact address match, so Notifications is not
 * current on Templates.
 */
export function SettingsTabs({ page, tabs }: { page: string; tabs: SettingsTab[] }) {
  return <LinkTabs label={`${page} sections`} tabs={tabs} />
}
