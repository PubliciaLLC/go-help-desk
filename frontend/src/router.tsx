import { createRouter, createRoute, createRootRoute, lazyRouteComponent, redirect } from '@tanstack/react-router'
import { getMe } from '@/api/auth'
import { apiRefusal } from '@/api/client'
import { RouteError } from '@/components/RouteError'
import { getSetupStatus } from '@/api/setup'
import { getSettings } from '@/api/admin'
import { needsAfterUpgrade } from '@/lib/afterUpgrade'
import { rememberReturnTo, takeReturnTo } from '@/lib/returnTo'
import { useAuthStore } from '@/store/auth'
import { useDrawerStore } from '@/store/drawer'
import { RootShell } from '@/components/theme/RootShell'
import { LoginPage } from '@/pages/LoginPage'
import { ConnectPage } from '@/pages/ConnectPage'
import { SetupPage } from '@/pages/SetupPage'
import { AccountPage } from '@/pages/AccountPage'
import { DashboardPage } from '@/pages/DashboardPage'
import { TicketListPage } from '@/pages/TicketListPage'
import { NewTicketPage } from '@/pages/NewTicketPage'
import { TicketDetailPage } from '@/pages/TicketDetailPage'
import { GuestTicketPage } from '@/pages/GuestTicketPage'
import { GuestTicketViewPage } from '@/pages/GuestTicketViewPage'
import { GuestTrackPage } from '@/pages/GuestTrackPage'
import { SignupPage } from '@/pages/SignupPage'
import { VerifyEmailPage } from '@/pages/VerifyEmailPage'
import { ForgotPasswordPage } from '@/pages/ForgotPasswordPage'
import { ResetPasswordPage } from '@/pages/ResetPasswordPage'
import { MFACleanupRoute } from '@/pages/MFACleanupPage'
import { parseTicketSearch } from '@/lib/ticketSearch'
import { parseAuditSearch, type AuditSearch } from '@/lib/auditSearch'
import { kpiSearchFromRecord, kpiSearchToRecord } from '@/lib/kpi'

// Loaded on demand: few visitors open these. lazyRouteComponent reloads once if
// the file is gone after an upgrade.
const AfterUpgradePage = lazyRouteComponent(() => import('@/pages/AfterUpgradePage'), 'AfterUpgradePage')
const ReportsPage = lazyRouteComponent(() => import('@/pages/ReportsPage'), 'ReportsPage')
const UsersPage = lazyRouteComponent(() => import('@/pages/admin/UsersPage'), 'UsersPage')
const ImportUsersPage = lazyRouteComponent(() => import('@/pages/admin/ImportUsersPage'), 'ImportUsersPage')
const UserDetailPage = lazyRouteComponent(() => import('@/pages/admin/UserDetailPage'), 'UserDetailPage')
const GroupsPage = lazyRouteComponent(() => import('@/pages/admin/GroupsPage'), 'GroupsPage')
const CategoriesPage = lazyRouteComponent(() => import('@/pages/admin/CategoriesPage'), 'CategoriesPage')
const StatusesPage = lazyRouteComponent(() => import('@/pages/admin/StatusesPage'), 'StatusesPage')
const RolesPage = lazyRouteComponent(() => import('@/pages/admin/RolesPage'), 'RolesPage')
const GeneralSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/GeneralSettingsPage'), 'GeneralSettingsPage')
const FeaturesSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/FeaturesSettingsPage'), 'FeaturesSettingsPage')
const BrandingSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/BrandingSettingsPage'), 'BrandingSettingsPage')
const EmailSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/EmailSettingsPage'), 'EmailSettingsPage')
const EmailTemplatesSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/EmailTemplatesSettingsPage'), 'EmailTemplatesSettingsPage')
const EmailSendingSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/EmailSendingSettingsPage'), 'EmailSendingSettingsPage')
const AttachmentSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AttachmentSettingsPage'), 'AttachmentSettingsPage')
const GuestAccessSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/GuestAccessSettingsPage'), 'GuestAccessSettingsPage')
const AuthenticationSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AuthenticationSettingsPage'), 'AuthenticationSettingsPage')
const SAMLSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AuthenticationSettingsPage'), 'SAMLSettingsPage')
const OIDCSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AuthenticationSettingsPage'), 'OIDCSettingsPage')
const APISettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AuthenticationSettingsPage'), 'APISettingsPage')
const MCPSettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AuthenticationSettingsPage'), 'MCPSettingsPage')
const ConnectedAppsPage = lazyRouteComponent(() => import('@/pages/admin/settings/AuthenticationSettingsPage'), 'ConnectedAppsPage')
const PrivacySettingsPage = lazyRouteComponent(() => import('@/pages/admin/settings/PrivacySettingsPage'), 'PrivacySettingsPage')
const TagsPage = lazyRouteComponent(() => import('@/pages/admin/TagsPage'), 'TagsPage')
const CannedResponsesPage = lazyRouteComponent(() => import('@/pages/admin/CannedResponsesPage'), 'CannedResponsesPage')
const CustomFieldsPage = lazyRouteComponent(() => import('@/pages/admin/CustomFieldsPage'), 'CustomFieldsPage')
const APIKeysPage = lazyRouteComponent(() => import('@/pages/admin/APIKeysPage'), 'APIKeysPage')
const AdminAuditPage = lazyRouteComponent(() => import('@/pages/admin/AdminAuditPage'), 'AdminAuditPage')
const OAuthClientsPage = lazyRouteComponent(() => import('@/pages/admin/OAuthClientsPage'), 'OAuthClientsPage')
const WebhooksPage = lazyRouteComponent(() => import('@/pages/admin/WebhooksPage'), 'WebhooksPage')
const RoutingPage = lazyRouteComponent(() => import('@/pages/admin/RoutingPage'), 'RoutingPage')

// The router's location of the navigation being guarded: where the person was going.
interface Here {
  location: { pathname: string; searchStr: string }
}

async function requireAuth({ location }: Here) {
  const { user, setUser } = useAuthStore.getState()
  let me = user
  if (!me) {
    try {
      me = await getMe()
      setUser(me)
    } catch (err) {
      // An answer that refuses the session goes to sign-in. No answer, or a
      // server fault, says nothing about the session: RouteError says so instead.
      const { status } = apiRefusal(err)
      if (status === undefined || status >= 500) throw err
      throw redirect({ to: '/login' })
    }
  }
  // A restricted session (S1) has one page: the cleanup screen. Checked here,
  // before any page renders, for a user loaded earlier as well as a fresh one.
  if (me.mfa_cleanup_required) {
    // Remembered, so a verified proof returns the person here (lib/returnTo.ts).
    rememberReturnTo(location.pathname + location.searchStr)
    throw redirect({ to: '/mfa-cleanup' })
  }
}

async function requireAdmin(here: Here) {
  await requireAuth(here)
  const { user } = useAuthStore.getState()
  if (user?.role !== 'admin') throw redirect({ to: '/dashboard' })
}

// Staff and administrators: Reports reads GET /reports/kpi, which answers a
// requester 403. The nav item is hidden for them; this is the guard.
async function requireStaff(here: Here) {
  await requireAuth(here)
  if (useAuthStore.getState().user?.role === 'user') throw redirect({ to: '/dashboard' })
}

// ── Root ──────────────────────────────────────────────────────────────────────
// The shell adds the appearance switch to the pages that have no sidebar (#709).
const rootRoute = createRootRoute({ component: RootShell })

// ── Public ────────────────────────────────────────────────────────────────────
const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  component: LoginPage,
})

// The consent page an app sends a person to. Public: it reads its own
// handle, asks the server what it is, and sends the person to /login itself when
// the answer needs a session. No guard here, or the sign-in would lose the query.
const connectRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/connect',
  component: ConnectPage,
})

// Only accessible when no users exist yet; redirects to /login otherwise.
const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  beforeLoad: async () => {
    const { needed } = await getSetupStatus()
    if (!needed) throw redirect({ to: '/login' })
  },
  component: SetupPage,
})

// ── Authenticated ─────────────────────────────────────────────────────────────
// An administrator on an install upgraded to 1.3.0 is taken to the post-upgrade
// wizard from the page sign-in lands on, until it has been finished or skipped.
// Only the dashboard asks: a deep link to a ticket is not interrupted, and the
// wizard is not a trap, since every step can be skipped. A settings read that
// fails lets them through; the wizard is not worth locking anyone out of the app.
//
// Before that, a sign-in that was interrupted on the way to somewhere (the
// consent page, an expired session) goes back there. Every sign-in that does not
// pass through the login page's own code (SAML, OIDC) lands here, so this is
// where it is read; the login page reads it for the rest. Cleared on the way, so
// the wizard is asked at the next landing and nothing is replayed.
async function dashboardGuard(here: Here) {
  await requireAuth(here)
  // A round trip through the identity provider ("Confirm it's you", see
  // ReauthDialog) comes back here. The person was in the middle of something:
  // take them back to it, once, before anything else is asked of them.
  const back = takeReturnTo()
  if (back) {
    // `href`, not `to` and `search`: the router's serializer would quote a query
    // value that parses as JSON (`page=2` would come back as `page="2"`), and a
    // `?` inside a value would be cut. takeReturnTo has checked the address:
    // one slash, on this site, never the sign-in page.
    throw redirect({ href: back })
  }
  if (useAuthStore.getState().user?.role !== 'admin') return
  let settings: Record<string, unknown>
  try {
    settings = await getSettings()
  } catch {
    return
  }
  if (needsAfterUpgrade(settings)) throw redirect({ to: '/after-upgrade' })
}

const dashboardRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/dashboard',
  beforeLoad: dashboardGuard,
  component: DashboardPage,
})

// The wizard itself: administrators only, and only while it has not been
// answered, so it cannot be reopened by typing the address.
const afterUpgradeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/after-upgrade',
  beforeLoad: async (here) => {
    await requireAdmin(here)
    if (!needsAfterUpgrade(await getSettings())) throw redirect({ to: '/dashboard' })
  },
  component: AfterUpgradePage,
})

// #131: the address holds the whole state of the page (range, dates, filters),
// so a refresh or a shared link shows the same board.
const reportsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/reports',
  beforeLoad: requireStaff,
  validateSearch: (search: Record<string, unknown>) => kpiSearchToRecord(kpiSearchFromRecord(search)),
  component: ReportsPage,
})

const ticketsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/tickets',
  beforeLoad: requireAuth,
  // The ticket list keeps its whole search in the address. The old
  // status=<id> and reporter=<id> links (Dashboard, the user page) are read by
  // the same parser, as one-value lists and a requester.
  validateSearch: (search: Record<string, unknown>) => parseTicketSearch(search),
  component: TicketListPage,
})

const newTicketRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/tickets/new',
  beforeLoad: requireAuth,
  component: NewTicketPage,
})

const accountRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/account',
  beforeLoad: requireAuth,
  component: AccountPage,
})

const ticketDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/tickets/$id',
  beforeLoad: requireAuth,
  component: TicketDetailPage,
})

// ── Admin ─────────────────────────────────────────────────────────────────────
const adminUsersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/users',
  beforeLoad: requireAdmin,
  component: UsersPage,
})

const adminUsersImportRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/users/import',
  beforeLoad: requireAdmin,
  component: ImportUsersPage,
})

const adminUserDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/users/$id',
  beforeLoad: requireAdmin,
  component: UserDetailPage,
})

const adminGroupsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/groups',
  beforeLoad: requireAdmin,
  component: GroupsPage,
})

const adminRolesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/roles',
  beforeLoad: requireAdmin,
  component: RolesPage,
})

const adminCategoriesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/categories',
  beforeLoad: requireAdmin,
  component: CategoriesPage,
})

const adminStatusesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/statuses',
  beforeLoad: requireAdmin,
  component: StatusesPage,
})

// System -> settings pages (#674). One flat route per page, like every other
// admin route: no layout route and no Outlet, so a page is one component.
const adminSettingsGeneralRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/general',
  beforeLoad: requireAdmin,
  component: GeneralSettingsPage,
})
const adminSettingsFeaturesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/features',
  beforeLoad: requireAdmin,
  component: FeaturesSettingsPage,
})
const adminSettingsBrandingRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/branding',
  beforeLoad: requireAdmin,
  component: BrandingSettingsPage,
})
const adminSettingsEmailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/email',
  beforeLoad: requireAdmin,
  component: EmailSettingsPage,
})
const adminSettingsEmailTemplatesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/email/templates',
  beforeLoad: requireAdmin,
  component: EmailTemplatesSettingsPage,
})
const adminSettingsEmailSendingRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/email/sending',
  beforeLoad: requireAdmin,
  component: EmailSendingSettingsPage,
})
const adminSettingsAttachmentRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/attachments',
  beforeLoad: requireAdmin,
  component: AttachmentSettingsPage,
})
const adminSettingsGuestAccessRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/guest-access',
  beforeLoad: requireAdmin,
  component: GuestAccessSettingsPage,
})
const adminSettingsAuthenticationRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/authentication',
  beforeLoad: requireAdmin,
  component: AuthenticationSettingsPage,
})
const adminSettingsAuthenticationSAMLRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/authentication/saml',
  beforeLoad: requireAdmin,
  component: SAMLSettingsPage,
})
const adminSettingsAuthenticationOIDCRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/authentication/oidc',
  beforeLoad: requireAdmin,
  component: OIDCSettingsPage,
})
const adminSettingsAuthenticationAPIRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/authentication/api',
  beforeLoad: requireAdmin,
  component: APISettingsPage,
})
const adminSettingsAuthenticationMCPRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/authentication/mcp',
  beforeLoad: requireAdmin,
  component: MCPSettingsPage,
})
const adminSettingsAuthenticationConnectedAppsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/authentication/connected-apps',
  beforeLoad: requireAdmin,
  component: ConnectedAppsPage,
})
const adminSettingsPrivacyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings/privacy',
  beforeLoad: requireAdmin,
  component: PrivacySettingsPage,
})

// The settings used to be one page with six tabs. The tabs had no address, so
// the old address opens General, which is the tab it always opened. The
// redirect does not check the user: the page it lands on does.
const adminSettingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/settings',
  beforeLoad: () => {
    throw redirect({ to: '/admin/settings/general', replace: true })
  },
})

// #129: administrators only, as GET /admin/audit is. Staff read the history on
// a ticket, not the whole log.
const adminAuditRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/audit',
  beforeLoad: requireAdmin,
  // ?credential_id=<an API key's or an OAuth client's row id> opens the log
  // filtered to what that credential did; the two credential pages link here.
  validateSearch: (search: Record<string, unknown>): AuditSearch => parseAuditSearch(search),
  component: AdminAuditPage,
})

const adminTagsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/tags',
  beforeLoad: requireAdmin,
  component: TagsPage,
})

const adminCannedResponsesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/canned-responses',
  beforeLoad: requireAdmin,
  component: CannedResponsesPage,
})

const adminCustomFieldsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/custom-fields',
  beforeLoad: requireAdmin,
  // ?field=<id> opens that field's row; the Categories page links here.
  validateSearch: (search: Record<string, unknown>): { field?: string } =>
    typeof search.field === 'string' && search.field ? { field: search.field } : {},
  component: CustomFieldsPage,
})

const adminAPIKeysRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/api-keys',
  beforeLoad: requireAdmin,
  component: APIKeysPage,
})

const adminOAuthClientsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/oauth-clients',
  beforeLoad: requireAdmin,
  component: OAuthClientsPage,
})

const adminWebhooksRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/webhooks',
  beforeLoad: requireAdmin,
  component: WebhooksPage,
})

// Email Templates is now the Templates tab of System -> Email (#674). The
// query is kept, so a link to a template (?t=) still opens it.
const adminEmailTemplatesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/email-templates',
  beforeLoad: ({ search }) => {
    throw redirect({ to: '/admin/settings/email/templates', search, replace: true })
  },
})

const adminRoutingRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/admin/routing',
  beforeLoad: requireAdmin,
  component: RoutingPage,
})

// ── Guest ─────────────────────────────────────────────────────────────────────
const guestViewRoute = createRoute({
  getParentRoute: () => rootRoute,
  // No token in the path: it rides in the fragment, which is never sent to a
  // server and so cannot be logged by ours or by anything in front of it.
  path: '/g',
  component: GuestTicketViewPage,
})

const guestTrackRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/track',
  component: GuestTrackPage,
})

const submitRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/submit',
  component: GuestTicketPage,
})

const signupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/signup',
  component: SignupPage,
})

const verifyEmailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/verify-email',
  component: VerifyEmailPage,
})

const forgotPasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/forgot-password',
  component: ForgotPasswordPage,
})

const resetPasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/reset-password',
  component: ResetPasswordPage,
})

// ── Cleanup (S1) ──────────────────────────────────────────────────────────────
// The one page a restricted session may see, outside the app shell. It has no
// guard: the guards send a restricted session here, and a guard here would
// send it to itself. ?removedPasskey=1 (or true) is the variant shown after the person
// removed the passkey this session signed in with.
const mfaCleanupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/mfa-cleanup',
  // `1` is what lib/mfaCleanup.ts writes; `true` is what a typed route search gives.
  validateSearch: (search: Record<string, unknown>): { removedPasskey?: boolean } =>
    ['true', '1', true].includes(search.removedPasskey as string | boolean) ? { removedPasskey: true } : {},
  component: MFACleanupRoute,
})

// ── Index redirect ────────────────────────────────────────────────────────────
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  beforeLoad: async () => {
    const { needed } = await getSetupStatus()
    throw redirect({ to: needed ? '/setup' : '/dashboard' })
  },
  component: () => null,
})

export const router = createRouter({
  routeTree: rootRoute.addChildren([
    indexRoute,
    loginRoute,
    connectRoute,
    setupRoute,
    signupRoute,
    verifyEmailRoute,
    forgotPasswordRoute,
    resetPasswordRoute,
    mfaCleanupRoute,
    dashboardRoute,
    afterUpgradeRoute,
    reportsRoute,
    submitRoute,
    guestViewRoute,
    guestTrackRoute,
    ticketsRoute,
    newTicketRoute,
    ticketDetailRoute,
    accountRoute,
    adminUsersRoute,
    adminUsersImportRoute,
    adminUserDetailRoute,
    adminGroupsRoute,
    adminRolesRoute,
    adminCategoriesRoute,
    adminStatusesRoute,
    adminTagsRoute,
    adminCannedResponsesRoute,
    adminCustomFieldsRoute,
    adminAPIKeysRoute,
  adminOAuthClientsRoute,
  adminWebhooksRoute,
  adminEmailTemplatesRoute,
  adminRoutingRoute,
    adminSettingsRoute,
    adminSettingsGeneralRoute,
    adminSettingsFeaturesRoute,
    adminSettingsBrandingRoute,
    adminSettingsEmailRoute,
    adminSettingsEmailTemplatesRoute,
    adminSettingsEmailSendingRoute,
    adminSettingsAttachmentRoute,
    adminSettingsGuestAccessRoute,
    adminSettingsAuthenticationRoute,
    adminSettingsAuthenticationSAMLRoute,
    adminSettingsAuthenticationOIDCRoute,
    adminSettingsAuthenticationAPIRoute,
    adminSettingsAuthenticationMCPRoute,
    adminSettingsAuthenticationConnectedAppsRoute,
    adminSettingsPrivacyRoute,
    adminAuditRoute,
  ]),
  defaultErrorComponent: RouteError,
})

// A navigation closes the phone drawer (the Back button, a redirect). At its
// start, not when the new page appears: a drawer opened while that page is
// still loading was opened on purpose and stays. Not onBeforeNavigate: router-core
// stops emitting it once any redirect has happened.
router.subscribe('onBeforeLoad', ({ pathChanged }) => {
  if (pathChanged) useDrawerStore.getState().setOpen(false)
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
