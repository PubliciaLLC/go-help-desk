import type { Page } from '@playwright/test'

// The same shape the vitest component tests give api.get: a table of
// path -> response, falling back to an empty array/object rather than a
// network error for anything not named. These tests are about layout, not
// data, so the fixtures are the minimum each page needs to reach its
// authenticated, populated state.

// MCP connections: what GET /me adds for a session. On, with the address an
// app is given. Spread into every signed-in fixture below.
export const ME_CONNECTIONS = {
  connections_enabled: true,
  mcp_url: 'http://127.0.0.1:5183/mcp',
}

export const ME_STAFF = {
  id: 'u-staff',
  email: 'sam.staff@example.com',
  display_name: 'Sam Staff',
  role: 'staff',
  mfa_enabled: false,
  theme: 'device',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...ME_CONNECTIONS,
  // #676: the setting is off by default (admins only), so Available is not listed.
  can_use_available_queue: false,
  // 1.3.0 step-up: what GET /me tells a session. A staff member's keys are
  // creatable only while an administrator allows it; this install does not.
  reauth_methods: ['password'],
  needs_backup_factor: false,
  can_create_api_keys: false,
  api_key_max_lifetime_years: 2,
}

export const ME_REPORTER = {
  id: 'u-reporter',
  email: 'rita.reporter@example.com',
  display_name: 'Rita Reporter',
  role: 'user',
  mfa_enabled: false,
  theme: 'device',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  // A requester's /me carries the ways to confirm it is them, and neither key
  // field (REST-AUTHZ F13): requesters never create keys.
  reauth_methods: ['password'],
  needs_backup_factor: false,
  ...ME_CONNECTIONS,
}

export const ME_ADMIN = {
  id: 'u-admin',
  email: 'ada.admin@example.com',
  display_name: 'Ada Admin',
  role: 'admin',
  mfa_enabled: false,
  theme: 'device',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...ME_CONNECTIONS,
  can_use_available_queue: true,
  reauth_methods: ['password'],
  needs_backup_factor: false,
  can_create_api_keys: true,
  api_key_max_lifetime_years: 2,
}

export const STATUSES = [
  { id: 'st-new', name: 'New', kind: 'system', sort_order: 1, color: '#3b82f6', active: true, ticket_count: 3 },
  { id: 'st-resolved', name: 'Resolved', kind: 'system', sort_order: 2, color: '#22c55e', active: true, ticket_count: 0 },
  { id: 'st-closed', name: 'Closed', kind: 'system', sort_order: 3, color: '#6b7280', active: true, ticket_count: 0 },
]

export const CATEGORIES = [
  { id: 'cat-1', name: 'Hardware', active: true },
  { id: 'cat-2', name: 'Software', active: true },
]

// A single unbroken token long enough to overflow a 390px-wide box unless the
// element it sits in actually wraps it — the exact shape of bug the
// vacuous document.documentElement check (see mobile-layout.spec.ts) could
// never have caught, since nothing on the document itself ever overflowed.
const LONG_TOKEN =
  'https://example.com/a/very/long/path/segment/that/keeps/going/and/going/without/any/spaces/or/hyphens/to/break/on/1234567890'

// #426: ordinary prose long enough to wrap over several lines at 390px, with
// no hyphens (a hyphen is a legitimate break point, which would muddy the
// "no word split mid-word" check), and an unbroken 300-character URL that
// must still wrap rather than widen the page.
const longUrl = (path: string) => `https://example.com/${path}/`.padEnd(300, '0123456789abcdef')
export const DESCRIPTION_PROSE =
  'My laptop will not connect to the docking station since this morning. ' +
  'The display panel is dark and the keyboard does not respond at all. ' +
  'I need it working before the board meeting at three this afternoon.'
export const DESCRIPTION_URL = longUrl('vendor')
export const REPLY_PROSE =
  'Facilities logged the same fault last month on the third floor. Replacing the docking ' +
  'station fixed it then, so I have ordered a new one for you this morning.'
export const REPLY_URL = longUrl('courier')

export const TICKETS = [
  {
    id: 'tk-1',
    tracking_number: 'GHD-2026-000001',
    subject: 'Printer on fire, second floor',
    description: 'Smoke coming from the tray.',
    description_format: 'plain',
    category_id: 'cat-1',
    priority: 'critical',
    status_id: 'st-new',
    assignee_user_id: 'u-staff',
    created_at: '2026-09-20T10:00:00Z',
    updated_at: '2026-09-20T10:00:00Z',
    sla: null,
  },
  {
    id: 'tk-2',
    tracking_number: 'GHD-2026-000002',
    subject: 'VPN drops every hour on the hour',
    description: 'Started after the router firmware update.',
    description_format: 'plain',
    category_id: 'cat-2',
    priority: 'medium',
    status_id: 'st-new',
    created_at: '2026-09-21T09:00:00Z',
    updated_at: '2026-09-21T09:00:00Z',
    sla: null,
  },
  {
    id: 'tk-3',
    tracking_number: 'GHD-2026-000003',
    subject: `Deployment failing on ${LONG_TOKEN}`,
    description: 'Build pipeline points at the wrong artifact URL.',
    description_format: 'plain',
    category_id: 'cat-2',
    priority: 'high',
    status_id: 'st-new',
    created_at: '2026-09-22T09:00:00Z',
    updated_at: '2026-09-22T09:00:00Z',
    sla: null,
  },
]

// The other end of tk-1's one link — not in TICKETS above, since it does not
// need to appear in the ticket list itself, only be resolvable by id for
// LinkedTicketsPanel's own lookup.
export const LINKED_TICKET = {
  id: 'tk-4',
  tracking_number: 'GHD-2026-000004',
  subject: 'Duplicate printer smoke report from the third floor as well',
  description: 'Reported separately, same building.',
  description_format: 'plain',
  category_id: 'cat-1',
  priority: 'medium',
  status_id: 'st-new',
  created_at: '2026-09-20T11:00:00Z',
  updated_at: '2026-09-20T11:00:00Z',
  sla: null,
}

// The ticket the detail-page tests open. Deliberately not `{...TICKETS[0]}`:
// this fixture exists to populate every panel TicketDetailPage mounts (an
// assignee, a tag, a link, a custom field, an attachment pair) and to carry
// the long unbroken tokens that prove the page's text actually wraps, none of
// which belongs on the short, plain tickets the list-page tests check against.
export const TICKET_DETAIL = {
  id: 'tk-1',
  tracking_number: 'GHD-2026-000001',
  subject: `Printer on fire, second floor — see ${LONG_TOKEN}`,
  description: `${DESCRIPTION_PROSE}\n\nVendor thread: ${DESCRIPTION_URL}`,
  description_format: 'plain',
  category_id: 'cat-1',
  priority: 'critical',
  status_id: 'st-new',
  assignee_user_id: 'u-staff',
  created_at: '2026-09-20T10:00:00Z',
  updated_at: '2026-09-20T10:00:00Z',
  sla: null,
}

export const ASSIGNABLE_STAFF = [
  { id: 'u-staff', display_name: 'Sam Staff', assignable: true },
]

export const TAGS = [
  { id: 'tag-1', name: 'hardware', created_at: '2026-09-20T10:05:00Z' },
]

export const LINKS = [
  { source_id: TICKET_DETAIL.id, target_id: LINKED_TICKET.id, link_type: 'related_to' as const },
]

export const CUSTOM_FIELDS = [
  {
    ticket_id: TICKET_DETAIL.id,
    field_def_id: 'fld-1',
    field_name: 'Asset tag',
    field_type: 'text' as const,
    value: 'AST-00412',
    updated_at: '2026-09-20T10:05:00Z',
  },
]

export const REPLIES = [
  {
    id: 'rep-1',
    ticket_id: TICKET_DETAIL.id,
    author_id: 'u-staff',
    author_name: 'Sam Staff',
    body: `${REPLY_PROSE} Tracking: ${REPLY_URL}`,
    body_format: 'plain',
    internal: false,
    notify_customer: true,
    created_at: '2026-09-20T11:00:00Z',
  },
]

// One ordinary attachment and one quarantined attachment carrying two
// provider verdicts, so the tap-target pass actually exercises HashLine,
// ReputationLine's "Show all N services" toggle and both providers'
// "Open … report" links — none of which mount at all with an empty list.
export const ATTACHMENTS = [
  {
    id: 'att-1',
    ticket_id: TICKET_DETAIL.id,
    filename: 'tray-smoke.jpg',
    mime_type: 'image/jpeg',
    size_bytes: 204800,
    created_at: '2026-09-20T10:10:00Z',
    detected_mime: 'image/jpeg',
    sha256: 'a1b2c3d4e5f60718293a4b5c6d7e8f90112233445566778899aabbccddeeff0',
    virus_name: null,
    mismatch: false,
    reputation_url: null,
    reputation: null,
  },
  {
    id: 'att-2',
    ticket_id: TICKET_DETAIL.id,
    filename: 'firmware_update.exe',
    mime_type: 'application/zip',
    size_bytes: 51200,
    created_at: '2026-09-20T10:12:00Z',
    detected_mime: 'application/vnd.microsoft.portable-executable',
    sha256: 'ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100',
    virus_name: 'Trojan.Generic.Test',
    mismatch: true,
    reputation_url: 'https://www.virustotal.com/gui/file/ffeeddccbbaa99887766554433221100',
    reputation: {
      state: 'detected',
      detected: 60,
      total: 72,
      threat_name: 'Trojan.Generic.Test',
      analysed_at: '2026-09-19T00:00:00Z',
      provider: 'VirusTotal',
      provider_key: 'virustotal',
      fetched_at: '2026-09-20T10:12:00Z',
      known_feeds: null,
      providers: [
        {
          provider: 'VirusTotal',
          provider_key: 'virustotal',
          state: 'detected',
          detected: 60,
          total: 72,
          threat_name: 'Trojan.Generic.Test',
          known_feeds: null,
          analysed_at: '2026-09-19T00:00:00Z',
          fetched_at: '2026-09-20T10:12:00Z',
          link_url: 'https://www.virustotal.com/gui/file/ffeeddccbbaa99887766554433221100',
          recheckable: false,
          inline: true,
        },
        {
          provider: 'MetaDefender',
          provider_key: 'metadefender',
          state: 'detected',
          detected: 40,
          total: 44,
          threat_name: 'Trojan.Generic.Test',
          known_feeds: null,
          analysed_at: '2026-09-19T00:00:00Z',
          fetched_at: '2026-09-20T10:12:00Z',
          link_url: 'https://metadefender.opswat.com/results/file/ffeeddccbbaa99887766554433221100',
          recheckable: false,
          inline: false,
        },
      ],
    },
  },
]

/**
 * Routes every /api/v1/* call the four in-scope pages make to a fixture,
 * falling back to `{ data: [] }` for anything not named — the same
 * fallback the existing vitest component-test mocks use.
 */
// #443: the same ticket with Markdown text: a 300-character link, a wide table
// and a long line of code, the three things that could push the page sideways.
export const MARKDOWN_DETAIL = {
  ...TICKET_DETAIL,
  description:
    `Intro with **bold** and a [long link](${DESCRIPTION_URL}).\n\n` +
    `| ${Array.from({ length: 12 }, (_, i) => `column ${i} heading`).join(' | ')} |\n` +
    `|${' --- |'.repeat(12)}\n` +
    `| ${Array.from({ length: 12 }, (_, i) => `cell number ${i} value`).join(' | ')} |\n\n` +
    '```bash\n' + 'echo ' + 'x'.repeat(200) + '\n```\n',
  description_format: 'markdown',
}
export const MARKDOWN_REPLIES = [
  { ...REPLIES[0], body: `A [reply link](${REPLY_URL}) and\n\n- one\n- two\n\n> quoted ${REPLY_URL}`, body_format: 'markdown' },
]

// #675: what GET /dashboard answers. One attention row has a 300-character
// subject with no break point, the shape that widens a page that does not wrap it.
export const LONG_SUBJECT = 'Q'.repeat(300)

const trendDays = Array.from({ length: 30 }, (_, i) => ({
  date: new Date(Date.UTC(2026, 9, 26 + i)).toISOString().slice(0, 10),
  created: 1 + (i % 5),
  resolved: i % 4,
}))

export const DASHBOARD_STAFF = {
  queues: [
    { key: 'assigned_to_me', count: 4 },
    { key: 'my_groups', count: 11 },
    { key: 'sla_breached', count: 1 },
    { key: 'sla_at_risk', count: 2 },
    { key: 'awaiting_my_reply', count: 3 },
  ],
  attention: [
    { reason: 'breached', since: '2026-11-21T09:14:03Z', ticket: { ...TICKETS[0], subject: LONG_SUBJECT } },
    { reason: 'at_risk', since: '2026-11-22T09:14:03Z', ticket: TICKETS[1] },
    { reason: 'reopened', since: '2026-11-24T07:40:11Z', ticket: { ...TICKETS[2], reopen_count: 1 } },
  ],
  volume: { tz: 'UTC', days: trendDays },
}

export const DASHBOARD_REQUESTER = {
  queues: [{ key: 'my_tickets', count: 6 }],
  attention: null,
  volume: null,
}

// #131: what GET /reports/kpi answers. One category and one person carry a
// 120-character name with no break point, the shape that widens a page that
// does not truncate it.
export const LONG_CATEGORY = 'C'.repeat(120)
const kpiDays = Array.from({ length: 30 }, (_, i) => ({
  date: new Date(Date.UTC(2026, 9, 26 + i)).toISOString().slice(0, 10),
  created: 1 + (i % 5),
  resolved: i % 4,
}))
const change = (kind: 'relative' | 'points', value: number) => ({ kind, state: 'change', value })

export const KPI_RESPONSE = {
  tz: 'UTC',
  period: { from: '2026-10-26', to: '2026-11-24', days: 30 },
  previous: { from: '2026-09-26', to: '2026-10-25', days: 30 },
  filters: { category_id: null, priority: [], assignee_group_id: null },
  sla_enabled: true,
  measures: {
    current: {
      created: 84,
      resolved: 79,
      time_to_resolve: { count: 79, median_seconds: 52200, p90_seconds: 345600 },
      first_response: { count: 61, median_seconds: 3900 },
      sla: { tracked: 61, met: 52, response_met: 57, resolution_met: 54, met_rate: 0.8525, response_met_rate: 0.9344, resolution_met_rate: 0.8852 },
      reopen: { reopened: 4, rate: 0.0506 },
    },
    previous: {
      created: 72,
      resolved: 70,
      time_to_resolve: { count: 70, median_seconds: 55000, p90_seconds: 300000 },
      first_response: { count: 55, median_seconds: 4200 },
      sla: { tracked: 55, met: 44, response_met: 50, resolution_met: 48, met_rate: 0.8, response_met_rate: 0.9091, resolution_met_rate: 0.8727 },
      reopen: { reopened: 0, rate: 0 },
    },
    change: {
      created: change('relative', 0.1667),
      resolved: change('relative', 0.1286),
      time_to_resolve_median: change('relative', -0.0509),
      time_to_resolve_p90: change('relative', 0.152),
      first_response_median: change('relative', -0.0714),
      sla_met_rate: change('points', 0.0532),
      sla_response_met_rate: change('points', 0.0253),
      sla_resolution_met_rate: change('points', 0.0125),
      reopen_rate: change('points', 0.0506),
    },
  },
  volume: {
    days: kpiDays,
    by_category: [
      { id: 'cat-long', name: LONG_CATEGORY, count: 31 },
      { id: 'cat-1', name: 'Hardware', count: 20 },
    ],
    by_priority: [
      { priority: 'critical', count: 2 },
      { priority: 'high', count: 9 },
      { priority: 'medium', count: 60 },
      { priority: 'low', count: 13 },
    ],
  },
  backlog: {
    as_of: '2026-11-24T10:15:00Z',
    total: 42,
    buckets: [
      { key: '0_2', min_days: 0, max_days: 2, count: 17 },
      { key: '3_7', min_days: 3, max_days: 7, count: 11 },
      { key: '8_30', min_days: 8, max_days: 30, count: 10 },
      { key: 'over_30', min_days: 31, max_days: null, count: 4 },
    ],
  },
  workload: {
    as_of: '2026-11-24T10:15:00Z',
    total: 42,
    by_assignee: [
      { id: 'u-staff', name: 'Sam Staff', count: 9 },
      { id: 'u-long', name: LONG_CATEGORY, count: 7 },
      { id: null, name: null, count: 6 },
    ],
    by_group: [
      { id: 'g1', name: 'Service Desk', count: 30 },
      { id: null, name: null, count: 3 },
    ],
  },
}

// A classification tree with descriptions, for the text beneath the chooser.
// Hardware has one that wraps over several lines at 320px and holds a token with
// no break point; Laptop has its own; Battery has none (so it shows Laptop's);
// Software and its OS have none at all.
export const CTI_DESCRIPTIONS = {
  hardware: 'Laptops, docks and monitors.\nFor phones see Mobile. ' + 'https://example.com/'.padEnd(120, 'x'),
  laptop: 'Anything with a keyboard that you carry.',
  dock: 'Docking stations and their power bricks.',
  markup: '<b>not bold</b> & <i>not italic</i>',
}
export const CTI_CATEGORIES = [
  { id: 'cat-hw', name: 'Hardware', description: CTI_DESCRIPTIONS.hardware, sort_order: 1, active: true },
  { id: 'cat-sw', name: 'Software', description: '', sort_order: 2, active: true },
  { id: 'cat-mk', name: 'Markup', description: CTI_DESCRIPTIONS.markup, sort_order: 3, active: true },
]
const CTI_TYPES: Record<string, object[]> = {
  'cat-hw': [{ id: 'ty-lap', category_id: 'cat-hw', name: 'Laptop', description: CTI_DESCRIPTIONS.laptop, sort_order: 1, active: true }],
  'cat-sw': [{ id: 'ty-os', category_id: 'cat-sw', name: 'OS', description: '', sort_order: 1, active: true }],
}
const CTI_ITEMS: Record<string, object[]> = {
  'ty-lap': [
    { id: 'it-dock', type_id: 'ty-lap', name: 'Dock', description: CTI_DESCRIPTIONS.dock, sort_order: 1, active: true },
    { id: 'it-bat', type_id: 'ty-lap', name: 'Battery', description: '', sort_order: 2, active: true },
  ],
}

// Serves CTI_CATEGORIES and the types and items under them. Registered after
// mockApi, whose catch-all would otherwise answer with an empty list (Playwright
// runs the most recently registered matching route first).
export async function mockCti(page: Page) {
  await page.route('**/api/v1/categories**', async (route) => {
    // ['api', 'v1', 'categories', id?, 'types'?, typeId?, 'items'?]
    const parts = new URL(route.request().url()).pathname.split('/').filter(Boolean)
    if (parts.length === 3) return route.fulfill({ json: CTI_CATEGORIES })
    if (parts.length === 5) return route.fulfill({ json: CTI_TYPES[parts[3]] ?? [] })
    if (parts.length === 7) return route.fulfill({ json: CTI_ITEMS[parts[5]] ?? [] })
    return route.fallback()
  })
}

export async function mockApi(
  page: Page,
  opts: {
    me?: object
    ticket?: object
    replies?: object[]
    kpi?: object
    categories?: object[]
    /** What GET /admin/security-warnings answers; by default the empty list every unknown path gets. */
    warnings?: object
  } = {},
) {
  const me = opts.me ?? ME_STAFF
  const byPath: Record<string, unknown> = {
    '/api/v1/me': me,
    '/api/v1/site': { name: 'Go Help Desk', logo_url: '', version: '1.3.0' },
    '/api/v1/statuses': STATUSES,
    '/api/v1/dashboard': (me as { role?: string }).role === 'user' ? DASHBOARD_REQUESTER : DASHBOARD_STAFF,
    '/api/v1/tickets': TICKETS,
    '/api/v1/categories': opts.categories ?? CATEGORIES,
    '/api/v1/reports/kpi': opts.kpi ?? KPI_RESPONSE,
    [`/api/v1/tickets/${TICKET_DETAIL.id}`]: opts.ticket ?? TICKET_DETAIL,
    [`/api/v1/tickets/${LINKED_TICKET.id}`]: LINKED_TICKET,
    [`/api/v1/tickets/${TICKET_DETAIL.id}/attachments`]: ATTACHMENTS,
    [`/api/v1/tickets/${TICKET_DETAIL.id}/replies`]: opts.replies ?? REPLIES,
    [`/api/v1/tickets/${TICKET_DETAIL.id}/history`]: [],
    [`/api/v1/tickets/${TICKET_DETAIL.id}/links`]: LINKS,
    [`/api/v1/tickets/${TICKET_DETAIL.id}/tags`]: TAGS,
    [`/api/v1/tickets/${TICKET_DETAIL.id}/custom-fields`]: CUSTOM_FIELDS,
    [`/api/v1/tickets/${TICKET_DETAIL.id}/canned-responses`]: [],
    '/api/v1/staff': ASSIGNABLE_STAFF,
    '/api/v1/groups': [],
    '/api/v1/admin/users': [],
    // Which settings ask for a fresh proof when saved (1.3.0); the lock icon.
    '/api/v1/admin/settings/policy': { step_up: ['mfa_enabled', 'audit_retention_days'], server_kept: ['site_logo_url'] },
    ...(opts.warnings ? { '/api/v1/admin/security-warnings': opts.warnings } : {}),
    // An install the post-upgrade wizard has already been through. Without it
    // an administrator opening the dashboard is sent to /after-upgrade, which
    // is not what these layout tests are about (see after-upgrade.spec.ts).
    '/api/v1/admin/settings': { post_upgrade_130_seen: true },
    // The mock ticket's field as the ticket page resolves it: active and attached
    // to the ticket's category. Without it the value is "detached", read-only,
    // and the card shows no Edit button for the tap-target scan to measure.
    '/api/v1/tickets/fields': [
      {
        id: 'asg-1',
        field_def_id: CUSTOM_FIELDS[0].field_def_id,
        field_def: {
          id: CUSTOM_FIELDS[0].field_def_id,
          name: CUSTOM_FIELDS[0].field_name,
          field_type: CUSTOM_FIELDS[0].field_type,
          sort_order: 1,
          active: true,
          created_at: '2026-09-20T10:00:00Z',
        },
        scope_type: 'category',
        scope_id: TICKET_DETAIL.category_id,
        sort_order: 1,
        visible_on_new: true,
        required_on_new: false,
      },
    ],
  }

  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname
    if (path in byPath) {
      await route.fulfill({ json: byPath[path] })
      return
    }
    // /categories/:id/types and /types/:id/items — no CTI fixtures needed
    // for a layout check, so every one of these is "none configured".
    await route.fulfill({ json: [] })
  })
}

// #522: admin pages. 300 characters with no break point, in the shapes admins
// actually type: a name, a description, a URL. One token per field so a page
// that fails to wrap it widens by ~2000px rather than by a hair.
export const LONG_NAME = 'N'.repeat(300)
export const LONG_DESC = 'D'.repeat(300)
export const LONG_ADMIN_URL = 'https://hooks.example.com/' + 'u'.repeat(274)
export const LONG_EMAIL = 'e'.repeat(60) + '.' + 'f'.repeat(60) + '@' + 'g'.repeat(60) + '.example.com'

export const SAML_CERT = '-----BEGIN CERTIFICATE-----\nMIIBszCCAVmgAwIBAgIUQ0hlYXBlc3RDZXJ0\n-----END CERTIFICATE-----\n'

const LONG_GROUP = { id: 'grp-1', name: LONG_NAME, description: LONG_DESC, active: true }

// ── Site icon (#708) ─────────────────────────────────────────────────────────

/** A 1 x 1 transparent PNG: what every generated icon is served as here. */
export const TINY_PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==',
  'base64',
)

const ICON_VERSION = '9f1c2a7b3d4e5f60'
const ICON_FILES: Array<[string, number[]]> = [
  ['favicon.ico', [16, 32, 48]],
  ['favicon-16.png', [16]],
  ['favicon-32.png', [32]],
  ['apple-touch-icon.png', [180]],
  ['icon-192.png', [192]],
  ['icon-512.png', [512]],
  ['icon-maskable-512.png', [512]],
]

/** GET /admin/settings/icon before anything is uploaded. */
export const NO_SITE_ICON = {
  set: false,
  background: '#ffffff',
  version: '',
  source_size: 0,
  updated_at: null,
  files: [],
}

/** The same with an icon stored: seven files, in the order the server lists them. */
export function siteIconSet(background = '#ffffff') {
  return {
    set: true,
    background,
    version: ICON_VERSION,
    source_size: 1024,
    updated_at: '2026-11-25T10:00:00Z',
    files: ICON_FILES.map(([name, sizes]) => ({
      name,
      url: `/api/v1/branding/icons/${name}?v=${ICON_VERSION}`,
      sizes,
      bytes: 1000,
    })),
  }
}

/**
 * The four admin icon routes and the public icon files, as a small stateful
 * stand-in: an upload stores an icon, a PATCH changes its colour, a DELETE
 * clears it. Call after mockAdminApi, whose fixture says "no icon".
 * `requests` collects what the page sent.
 */
export async function mockSiteIcon(page: Page, opts: { set?: boolean } = {}) {
  let status: object = opts.set ? siteIconSet() : NO_SITE_ICON
  const requests: Array<{ method: string; body: string | null }> = []
  await page.route('**/api/v1/branding/icons/**', (route) =>
    route.fulfill({ status: 200, contentType: 'image/png', body: TINY_PNG }),
  )
  await page.route('**/api/v1/admin/settings/icon', async (route) => {
    const req = route.request()
    const method = req.method()
    requests.push({ method, body: req.postData() })
    if (method === 'DELETE') {
      status = NO_SITE_ICON
      return route.fulfill({ status: 204 })
    }
    if (method === 'POST') {
      const colour = /name="background"\r\n\r\n(#[0-9a-fA-F]{6})/.exec(req.postData() ?? '')?.[1]
      status = siteIconSet(colour)
    }
    if (method === 'PATCH') status = siteIconSet((req.postDataJSON() as { background: string }).background)
    return route.fulfill({ json: status })
  })
  return { requests }
}

export const LONG_USER = {
  id: 'u-long',
  email: LONG_EMAIL,
  display_name: LONG_NAME,
  role: 'staff',
  disabled: false,
  auth_type: 'local',
  has_password: true,
  mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  groups: [LONG_GROUP],
}

// The same page, short data: Users scrolled sideways with nothing long in it.
export const SHORT_USER = { ...LONG_USER, id: 'u-short', email: 'a@b.co', display_name: 'Al', groups: [] }

/**
 * Layers long-data fixtures for every admin endpoint over mockApi. Registered
 * after it, so these win (Playwright matches the most recent route first).
 */
// The Sending screen (#872): mail set up in the settings, with a long host.
export const SMTP_VIEW = {
  source: 'settings',
  enabled: true,
  on: true,
  configured: true,
  config: { host: 'mail.' + 'h'.repeat(90) + '.example.com', port: 587, user: 'help', from: LONG_EMAIL, security: 'starttls' },
  password_set: true,
  password_unreadable: false,
  environment: { claims: false, missing: [], ignored: [] },
  stored: { host: 'mail.' + 'h'.repeat(90) + '.example.com', password_set: true },
  stored_overridden: false,
}

export async function mockAdminApi(
  page: Page,
  opts: {
    short?: boolean
    /** Merged over the settings dump, for a page that needs particular stored values. */
    settings?: Record<string, unknown>
    /** What GET /admin/security-warnings answers (the server problems bar and the dashboard's health card). */
    warnings?: object
  } = {},
) {
  await mockApi(page, { me: ME_ADMIN, warnings: opts.warnings })
  const n = opts.short ? 'Short' : LONG_NAME
  const d = opts.short ? 'Short' : LONG_DESC
  const u = opts.short ? 'https://x.example.com/h' : LONG_ADMIN_URL
  const group = { id: 'grp-1', name: n, description: d, active: true }
  const byPath: Record<string, unknown> = {
    '/api/v1/admin/users': opts.short ? [SHORT_USER] : [LONG_USER],
    [`/api/v1/admin/users/${LONG_USER.id}`]: LONG_USER,
    '/api/v1/admin/groups': [group, { ...group, id: 'grp-2' }],
    '/api/v1/admin/groups/grp-1/members': [LONG_USER],
    '/api/v1/admin/groups/grp-1/scopes': [{ group_id: 'grp-1', category_id: 'cat-1' }],
    '/api/v1/admin/categories': [{ id: 'cat-1', name: n, sort_order: 1, active: true }],
    '/api/v1/admin/categories/cat-1/types': [{ id: 'ty-1', category_id: 'cat-1', name: n, sort_order: 1, active: true }],
    '/api/v1/admin/categories/cat-1/types/ty-1/items': [{ id: 'it-1', type_id: 'ty-1', name: n, sort_order: 1, active: true }],
    '/api/v1/admin/categories/cat-1/groups': [group],
    '/api/v1/admin/categories/cat-1/types/ty-1/groups': [group],
    '/api/v1/statuses': [{ ...STATUSES[0], id: 'st-long', name: n, kind: 'custom' }, ...STATUSES],
    '/api/v1/admin/tags': [{ id: 'tag-long', name: n, created_at: '2026-09-20T10:05:00Z' }],
    '/api/v1/admin/canned-responses': [
      { id: 'cr-1', name: n, body: d, sort_order: 1, created_at: '2026-09-20T10:05:00Z' },
    ],
    // One select field with a long option and a long retired option, and one
    // inactive field (hidden until Show inactive is on).
    '/api/v1/admin/custom-fields': [
      { id: 'fld-long', name: n, field_type: 'select', options: [d], retired_options: [opts.short ? 'Retired' : 'R'.repeat(300)], place_count: 1, sort_order: 1, active: true, created_at: '2026-09-20T10:05:00Z' },
      { id: 'fld-off', name: n, field_type: 'number', place_count: 0, sort_order: 2, active: false, created_at: '2026-09-20T10:05:00Z' },
    ],
    '/api/v1/admin/custom-fields/fld-long/assignments': [
      {
        id: 'asg-1', field_def_id: 'fld-long', scope_type: 'item', scope_id: 'it-1', sort_order: 0, visible_on_new: true, required_on_new: true,
        category: { id: 'cat-1', name: n, active: true }, type: { id: 'ty-1', name: n, active: true }, item: { id: 'it-1', name: n, active: false },
      },
    ],
    '/api/v1/admin/custom-fields/fld-long/usage': {
      tickets_with_value: 3,
      values: [{ value: d, tickets: 3 }, { value: opts.short ? 'Retired' : 'R'.repeat(300), tickets: 0 }],
    },
    '/api/v1/admin/custom-fields/fld-off/assignments': [],
    '/api/v1/admin/custom-fields/fld-off/usage': { tickets_with_value: 0, values: [] },
    '/api/v1/admin/api-keys': [
      {
        id: 'key-1', name: n, user_id: LONG_USER.id, owner_name: n, owner_email: opts.short ? 'a@b.co' : LONG_EMAIL,
        scopes: ['tickets:read'], created_at: '2026-09-20T10:05:00Z',
      },
    ],
    '/api/v1/admin/oauth-clients': [
      { id: 'oc-1', client_id: d, name: n, scopes: ['tickets:read'], created_at: '2026-09-20T10:05:00Z', last_used_at: '2026-10-01T09:00:00Z', groups: [{ id: 'grp-1', name: n }] },
    ],
    '/api/v1/admin/webhooks': [
      {
        id: 'wh-1', url: u, url_masked: 'https://x.example.com/…', events: ['ticket.created'], enabled: true, created_at: '2026-09-20T10:05:00Z',
        // A chat hook with a custom layout, so the page's message layout editor is on screen (#697).
        payload_format: 'slack', filter: { category_ids: ['cat-1'], priorities: ['high'], group_ids: ['grp-1'], invert: false },
        message_layouts: { 'ticket.created': { subject: true, lines: ['priority', 'classification'] } },
        last_delivery: { at: '2026-09-20T10:05:00Z', status: 500, error: 'http_status' },
      },
    ],
    '/api/v1/admin/webhooks/message-fields': {
      fields: [
        { key: 'classification', label: 'Category, type and item' }, { key: 'holder', label: 'Group and assignee' },
        { key: 'priority', label: 'Priority' }, { key: 'status', label: 'Status' },
        { key: 'changes', label: 'Other changes' }, { key: 'reply', label: 'Reply text' },
      ],
      events: {
        'ticket.created': {
          offered: ['classification', 'holder', 'priority', 'changes'],
          defaults: Object.fromEntries(['slack', 'teams', 'discord'].map((f) => [
            f, { subject: true, lines: f === 'discord' ? ['changes'] : ['classification', 'holder', 'changes'] },
          ])),
        },
      },
    },
    '/api/v1/admin/sla/policies': [
      { id: 'sla-1', name: n, priority: 'high', response_target_min: 30, resolution_target_min: 240 },
    ],
    '/api/v1/admin/scopes': [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }],
    '/api/v1/admin/settings/icon': NO_SITE_ICON,
    '/api/v1/admin/email/smtp': SMTP_VIEW,
    '/api/v1/admin/settings': { sla_enabled: true, saml_enabled: false, setup_complete: true, post_upgrade_130_seen: true, ...opts.settings },
    '/api/v1/admin/saml': { configured: true, metadata_url: u, metadata_xml: '', cert_pem: SAML_CERT, cert_not_after: '2036-11-24T12:00:00Z', cert_generated: true, sp_metadata_url: u, sp_acs_url: u },
    '/api/v1/admin/oidc': { enabled: true, issuer_url: u, client_id: d, client_secret: '', redirect_url: u, configured: true },
    '/api/v1/admin/audit': {
      entries: [
        {
          id: 'au-1', entity_type: 'group', entity_id: 'grp-1', action: 'update', actor_id: 'u-admin',
          actor_name: n, created_at: '2026-09-20T10:05:00Z',
          before: { name: n }, after: { name: d }, names: {},
        },
      ],
      total: 1, total_capped: false, has_more: false,
    },
    '/api/v1/staff': [{ id: LONG_USER.id, display_name: n, email: opts.short ? 'a@b.co' : LONG_EMAIL }],
    '/api/v1/groups': [group],
  }
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname
    if (route.request().method() === 'GET' && path === '/api/v1/admin/users') {
      // The list is paged (C-14): the server answers one kind of account when
      // asked for a role, with the number of matches in X-Total-Count, which
      // the add-member picker, the Roles page and By Client read.
      const role = url.searchParams.get('role')
      const rows = (byPath[path] as { role: string }[]).filter((u) => !role || u.role === role)
      await route.fulfill({ json: rows, headers: { 'X-Total-Count': String(rows.length) } })
      return
    }
    if (route.request().method() === 'GET' && path in byPath) {
      await route.fulfill({ json: byPath[path] })
      return
    }
    await route.fallback()
  })
}

// ── The consent page ─────────────────────────────────────────────────────────

export const CONNECT_HANDLE = 'aGFuZGxlLWhhbmRsZS1oYW5kbGUtaGFuZGxlLWhhbmRsZS0x'
/** Where "the app" is: the address Allow and Cancel send the browser to. Answered with 204 so the page stays put. */
export const CONNECT_APP_CALLBACK = 'https://app.example.test/callback'

/** POST /connect/request for a pending request, as the server shapes it. */
export function connectDetails(role: 'user' | 'staff' | 'admin', over: Record<string, unknown> = {}) {
  const me = role === 'user' ? ME_REPORTER : role === 'staff' ? ME_STAFF : ME_ADMIN
  return {
    client_name: 'Claude',
    redirect: {
      kind: 'web',
      // The page follows only the origin it showed, so the mocked answers
      // (mockConnect) go to the same address the request names.
      host: 'app.example.test',
      registrable_domain: 'example.test',
      uri: CONNECT_APP_CALLBACK,
    },
    scopes_requested: ['tickets:read', 'tickets:write'],
    first_seen: true,
    existing_connections: 0,
    expires_at: '2026-11-27T12:10:00Z',
    you: { display_name: me.display_name, email: me.email, role },
    site_name: 'Go Help Desk',
    ...over,
  }
}

/**
 * Mock the consent page's three calls. `request` is what POST /connect/request
 * answers (an object, or a status and body for a refusal); the other two answer
 * with the app's callback. The bodies the page sent are pushed to `sent`.
 */
export async function mockConnect(
  page: Page,
  request: object | { status: number; json: object },
  sent: { path: string; body: unknown }[] = [],
) {
  await page.route('**/api/v1/connect/*', async (route) => {
    const path = new URL(route.request().url()).pathname.replace('/api/v1', '')
    sent.push({ path, body: route.request().postDataJSON() })
    if (path === '/connect/request') {
      if ('status' in request) return route.fulfill({ status: request.status, json: request.json })
      return route.fulfill({ json: request })
    }
    const query = path === '/connect/deny' ? 'error=access_denied' : 'code=abc'
    return route.fulfill({ json: { redirect_to: `${CONNECT_APP_CALLBACK}?${query}&state=s&iss=http%3A%2F%2F127.0.0.1` } })
  })
  await page.route(`${CONNECT_APP_CALLBACK}**`, (route) => route.fulfill({ status: 204 }))
  return sent
}
