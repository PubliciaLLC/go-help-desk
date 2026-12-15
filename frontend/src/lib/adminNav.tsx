import type { ReactNode } from 'react'
import {
  UsersIcon, SettingsIcon, HistoryIcon, FolderIcon, CircleDotIcon, ShieldIcon, UsersRoundIcon, TagIcon,
  SlidersIcon, KeyIcon, MessageSquareTextIcon, PlugIcon, WebhookIcon, RouteIcon, MailIcon,
  ToggleRightIcon, PaletteIcon, PaperclipIcon, DoorOpenIcon, LockIcon, EyeOffIcon,
} from 'lucide-react'

// The administrator's navigation, once (#594). The sidebar and the tab bar of a
// hub page both read this list, so a page cannot be in one and not the other.
// Order is the order on screen. Everything here is administrators only, Audit
// Log included: staff read the history on a ticket, not the whole log.

export interface AdminPage {
  label: string
  to: string
  icon: ReactNode
}

export interface AdminSection {
  id: string
  label: string
  pages: AdminPage[]
}

// A hub is a section whose pages are tabs on each of its own pages. It has no
// address of its own: its link opens its first page.
export interface AdminHub extends AdminSection {
  id: 'people' | 'tickets' | 'integrations'
  icon: ReactNode
}

const icon = 'h-4 w-4'

export const ADMIN_HUBS: AdminHub[] = [
  {
    id: 'people', label: 'People', icon: <UsersIcon className={icon} />,
    pages: [
      { to: '/admin/users', label: 'Users', icon: <UsersIcon className={icon} /> },
      { to: '/admin/groups', label: 'Groups', icon: <UsersRoundIcon className={icon} /> },
      { to: '/admin/roles', label: 'Roles', icon: <ShieldIcon className={icon} /> },
    ],
  },
  {
    id: 'tickets', label: 'Tickets', icon: <FolderIcon className={icon} />,
    pages: [
      { to: '/admin/categories', label: 'Categories', icon: <FolderIcon className={icon} /> },
      { to: '/admin/statuses', label: 'Statuses', icon: <CircleDotIcon className={icon} /> },
      { to: '/admin/tags', label: 'Tags', icon: <TagIcon className={icon} /> },
      { to: '/admin/custom-fields', label: 'Custom Fields', icon: <SlidersIcon className={icon} /> },
      { to: '/admin/canned-responses', label: 'Canned Responses', icon: <MessageSquareTextIcon className={icon} /> },
      { to: '/admin/routing', label: 'Routing', icon: <RouteIcon className={icon} /> },
    ],
  },
  {
    id: 'integrations', label: 'Integrations', icon: <PlugIcon className={icon} />,
    pages: [
      { to: '/admin/api-keys', label: 'API Keys', icon: <KeyIcon className={icon} /> },
      { to: '/admin/oauth-clients', label: 'OAuth Clients', icon: <PlugIcon className={icon} /> },
      { to: '/admin/webhooks', label: 'Webhooks', icon: <WebhookIcon className={icon} /> },
    ],
  },
]

// System is not a hub (#674): each of its pages keeps its own sidebar link.
// Email Templates is on the Email settings page, a tab beside Notifications,
// so it has no link of its own here.
export const SYSTEM_SECTION: AdminSection = {
  id: 'system', label: 'System',
  pages: [
    { to: '/admin/settings/general', label: 'General', icon: <SettingsIcon className={icon} /> },
    { to: '/admin/settings/features', label: 'Features', icon: <ToggleRightIcon className={icon} /> },
    { to: '/admin/settings/branding', label: 'Branding', icon: <PaletteIcon className={icon} /> },
    { to: '/admin/settings/email', label: 'Email', icon: <MailIcon className={icon} /> },
    { to: '/admin/settings/attachments', label: 'File Attachments', icon: <PaperclipIcon className={icon} /> },
    { to: '/admin/settings/guest-access', label: 'Guest Access', icon: <DoorOpenIcon className={icon} /> },
    { to: '/admin/settings/authentication', label: 'Authentication', icon: <LockIcon className={icon} /> },
    { to: '/admin/settings/privacy', label: 'Privacy', icon: <EyeOffIcon className={icon} /> },
    { to: '/admin/audit', label: 'Audit Log', icon: <HistoryIcon className={icon} /> },
  ],
}

// What the sidebar lists today, in order.
export const ADMIN_SECTIONS: AdminSection[] = [...ADMIN_HUBS, SYSTEM_SECTION]

// A path is a page's when it is the page's address or below it
// (/admin/users/u-1 is Users). The "/" is what keeps /admin/users-archive out.
export function pathMatches(pathname: string, to: string): boolean {
  return pathname === to || pathname.startsWith(to + '/')
}

export function hubOfPath(pathname: string): AdminHub | null {
  return ADMIN_HUBS.find((h) => h.pages.some((p) => pathMatches(pathname, p.to))) ?? null
}
