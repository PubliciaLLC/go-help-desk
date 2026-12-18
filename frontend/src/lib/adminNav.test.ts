import { describe, expect, it } from 'vitest'
import { ADMIN_HUBS, SYSTEM_SECTION, hubOfPath, pathMatches } from './adminNav'

// #594: the administrator's navigation is one list, read by the sidebar and by
// the tab bar of a hub page. These tests pin the list itself: the addresses it
// holds (none changed), the order DESIGN.md gives, and which path belongs to
// which hub.

// The addresses the sidebar linked to before #594. The set must not change.
const TODAY = [
  '/admin/users', '/admin/groups', '/admin/roles',
  '/admin/categories', '/admin/statuses', '/admin/tags', '/admin/custom-fields',
  '/admin/canned-responses', '/admin/routing',
  '/admin/api-keys', '/admin/oauth-clients', '/admin/webhooks',
  '/admin/settings/general', '/admin/settings/features', '/admin/settings/branding',
  '/admin/settings/email', '/admin/settings/attachments', '/admin/settings/guest-access',
  '/admin/settings/authentication', '/admin/settings/privacy', '/admin/audit',
]

describe('the admin pages', () => {
  it('lists every admin page once, at the address it has today', () => {
    const all = [...ADMIN_HUBS, SYSTEM_SECTION].flatMap((s) => s.pages.map((p) => p.to))
    expect(all).toHaveLength(21)
    expect([...all].sort()).toEqual([...TODAY].sort())
  })

  it('puts the hubs and their tabs in the DESIGN.md order', () => {
    expect(ADMIN_HUBS.map((h) => [h.id, h.label, h.pages.map((p) => `${p.label} ${p.to}`)])).toEqual([
      ['people', 'People', ['Users /admin/users', 'Groups /admin/groups', 'Roles /admin/roles']],
      ['tickets', 'Tickets', [
        'Categories /admin/categories', 'Statuses /admin/statuses', 'Tags /admin/tags',
        'Custom Fields /admin/custom-fields', 'Canned Responses /admin/canned-responses', 'Routing /admin/routing',
      ]],
      ['integrations', 'Integrations', [
        'API Keys /admin/api-keys', 'OAuth Clients /admin/oauth-clients', 'Webhooks /admin/webhooks',
      ]],
    ])
  })

  it('keeps System as the nine links #674 gave it', () => {
    expect(SYSTEM_SECTION.id).toBe('system')
    expect(SYSTEM_SECTION.pages.map((p) => p.label)).toEqual([
      'General', 'Features', 'Branding', 'Email', 'File Attachments', 'Guest Access',
      'Authentication', 'Privacy', 'Audit Log',
    ])
  })
})

describe('hubOfPath', () => {
  const hubTabs = ADMIN_HUBS.flatMap((h) => h.pages.map((p) => [p.to, h.id] as const))

  it.each(hubTabs)('finds the hub of %s', (path, id) => {
    expect(hubOfPath(path)?.id).toBe(id)
  })

  it.each([
    ['/admin/users/u-1', 'people'],
    ['/admin/users/', 'people'],
  ])("finds the hub of a user's page, %s", (path, id) => {
    expect(hubOfPath(path)?.id).toBe(id)
  })

  it.each([
    ...SYSTEM_SECTION.pages.map((p) => p.to),
    '/admin/audit/anything',
    '/dashboard', '/tickets', '/tickets/t-1', '/account', '/reports', '/admin', '/',
  ])('finds no hub on %s', (path) => {
    expect(hubOfPath(path)).toBeNull()
  })
})

describe('pathMatches', () => {
  it.each([
    ['/admin/users', '/admin/users', true],
    ['/admin/users/u-1', '/admin/users', true],
    ['/admin/users-archive', '/admin/users', false],
    ['/admin/usersx/u-1', '/admin/users', false],
    ['/admin/groups', '/admin/users', false],
    ['/admin', '/admin/users', false],
  ])('%s against %s is %s', (pathname, to, want) => {
    expect(pathMatches(pathname, to)).toBe(want)
  })
})
