import axios from 'axios'
import { api, extractErrorCode } from './client'
import { seg } from './seg'
import type { AdminUser, AdminUserSummary, Group, Category, TicketType, TicketItem, Status, APIKey, WebhookConfig, WebhookDeliveryRecord, WebhookFilter, WebhookMessageFields, WebhookMessageLayouts, WebhookPayloadFormat, Tag, CannedResponse, FieldDef, FieldPlacement, FieldUsage, Assignment, SLAPolicy, ScopeInfo, OAuthClient, AdminAuditListResponse } from './types'
import type { Role } from './types'
import type { Passkey } from './passkeys'

// DELETE where a not_found 404 means the row is already gone (#418). That is the
// outcome the caller asked for, so it resolves. Any other failure rejects,
// including the router's own 404 for a path that is not a route, which carries
// the code no_such_route and is a bug rather than a row that is gone.
async function deleteIfPresent(url: string, config?: { data: unknown }): Promise<void> {
  try {
    if (config) await api.delete(url, config)
    else await api.delete(url)
  } catch (err) {
    if (axios.isAxiosError(err) && err.response?.status === 404 && extractErrorCode(err) === 'not_found') return
    throw err
  }
}

// ── Site config (public) ──────────────────────────────────────────────────────

export interface SiteConfig {
  name: string
  logo_url: string
  version: string
  // Whether the instance accepts tickets from visitors with no account.
  guest_submission_enabled?: boolean
  // Whether the instance can send mail (#1124): the change dialog offers "Notify
  // the new requester" only while this is true.
  email_enabled?: boolean
  // Whether a guest may attach files (#445), and the limit that actually
  // applies per file in bytes: the lower of the guest setting and the
  // instance-wide maximum. The size is absent while attaching is off.
  guest_attachments_enabled?: boolean
  // Whether the guest form shows a Type, and an Item under it (#711). The
  // effective values: false while guest submission is off, Items false while
  // Types is. Absent reads as no.
  guests_show_types?: boolean
  guests_show_items?: boolean
  guest_attachment_max_bytes?: number
  // The extensions the instance accepts, present with the size.
  attachment_allowed_types?: string[]
  // The most files guests may attach to one ticket (#445), present with the size.
  guest_attachment_max_per_ticket?: number
  // Uploads the guests of one ticket may make per hour (#445), present with the size.
  guest_attachment_uploads_per_hour?: number
  // Copy recipients (WP-23): whether a signed-in person may copy others on a
  // ticket, and the most addresses one ticket may hold. Absent reads as off.
  ticket_cc_enabled?: boolean
  ticket_cc_max_per_ticket?: number
  // The guest position's copy switch (S6): with guest submission off, it is what
  // lets a requester copy (Copy recipients only). Off is both switches off.
  guest_cc_enabled?: boolean
  // Whether a copy recipient may upload files, through its own link or signed in (S8). Absent reads as
  // off. The per-file size and the per-ticket and per-hour limits come with it
  // while either upload switch is on.
  ticket_cc_attachments_enabled?: boolean
}

export async function getSiteConfig(): Promise<SiteConfig> {
  const res = await api.get<SiteConfig>('/site')
  return res.data
}

// ── Users ────────────────────────────────────────────────────────────────────

/**
 * The first 200 accounts, newest first, in one answer.
 *
 * GET /admin/users without `page` is page 1 of 50 (C-14), and `limit`/`offset`
 * are no longer read, so this says `page` and `per_page` outright. 200 is the
 * most the server gives in a page. It is not "all": a screen that needs every
 * account, or one kind of account, reads `listAllUsers`, and one that shows a
 * list pages with `listUsersPage`.
 */
export async function listUsers(): Promise<AdminUser[]> {
  const res = await api.get<AdminUser[]>('/admin/users', { params: { page: 1, per_page: MOST_USERS_PER_PAGE } })
  return res.data
}

export const USERS_PER_PAGE = 50
// The most the server returns in a page; it clamps anything larger.
const MOST_USERS_PER_PAGE = 200

export interface UserFilters {
  q?: string
  role?: Role | ''
  serviceAccount?: boolean
  /** true only disabled accounts, false only enabled ones; unset is both (#877). */
  disabled?: boolean
  perPage?: number
}

/**
 * One page of the admin user list (#449). The total is in X-Total-Count, not
 * the body. A request without `page` is page 1 of 50 too (C-14), but every
 * caller says what it wants.
 */
export async function listUsersPage(
  page: number,
  filters: UserFilters = {},
): Promise<{ users: AdminUser[]; total: number }> {
  const params: Record<string, string | number | boolean> = { page, per_page: filters.perPage ?? USERS_PER_PAGE }
  if (filters.q) params.q = filters.q
  if (filters.role) params.role = filters.role
  // true is only service accounts, false only people; absent is everyone (#420).
  if (filters.serviceAccount !== undefined) params.service_account = filters.serviceAccount
  if (filters.disabled !== undefined) params.disabled = filters.disabled
  const res = await api.get<AdminUser[]>('/admin/users', { params })
  const total = Number(res.headers?.['x-total-count'])
  return { users: res.data, total: Number.isFinite(total) ? total : res.data.length }
}

/**
 * Every account that matches, read a page at a time. For a picker that must
 * offer everyone of one kind (the staff who can join a group), not for a list of
 * all accounts: that is a page count, not a request count, away from slow.
 * Stops at the total, or at an empty page if the total was wrong.
 */
export async function listAllUsers(filters: Omit<UserFilters, 'perPage'> = {}): Promise<AdminUser[]> {
  const all: AdminUser[] = []
  for (let page = 1; ; page++) {
    const { users, total } = await listUsersPage(page, { ...filters, perPage: MOST_USERS_PER_PAGE })
    all.push(...users)
    if (users.length === 0 || all.length >= total) return all
  }
}

export async function getUser(id: string): Promise<AdminUser> {
  const res = await api.get<AdminUser>(`/admin/users/${seg(id)}`)
  return res.data
}

export async function createUser(input: {
  email: string
  display_name: string
  role: Role
  password?: string
}): Promise<AdminUserSummary> {
  const res = await api.post<AdminUserSummary>('/admin/users', input)
  return res.data
}

export async function updateUser(id: string, patch: {
  display_name?: string
  email?: string
  role?: Role
  disabled?: boolean
  reset_mfa?: boolean
}): Promise<AdminUser> {
  const res = await api.patch<AdminUser>(`/admin/users/${seg(id)}`, patch)
  return res.data
}

/**
 * Sets someone's password. revokeAPIKeys also deletes every API key they own
 * (#450); it is always sent, false included, so what was asked for is visible
 * on the wire.
 */
export async function adminResetPassword(id: string, newPassword: string, revokeAPIKeys = false): Promise<void> {
  await api.post(`/admin/users/${seg(id)}/password`, { new_password: newPassword, revoke_api_keys: revokeAPIKeys })
}

/** One user's passkeys, as the owner sees them on their Account page (#615). */
export async function listUserPasskeys(id: string): Promise<Passkey[]> {
  const res = await api.get<Passkey[] | null>(`/admin/users/${seg(id)}/passkeys`)
  // An account with no passkeys comes back as JSON null, not [].
  return res.data ?? []
}

/** Removes one passkey and ends that user's sessions. Refused for your own account (409). */
export async function removeUserPasskey(id: string, credId: string): Promise<void> {
  await api.delete(`/admin/users/${seg(id)}/passkeys/${seg(credId)}`)
}

/**
 * Clears the account's SAML and OIDC subjects, so its next single sign-on links
 * it by address again. Nothing else about the account changes and nobody is
 * signed out. Asks for a fresh proof of identity; refused (400) for an
 * administrator with no password, whose binding is their only way in.
 */
export async function clearSSOBinding(id: string): Promise<void> {
  await api.delete(`/admin/users/${seg(id)}/sso-binding`, { _localProof: true })
}

/**
 * Exempts an administrator from the allowed-domain list, or ends the exemption.
 * Asks for a fresh proof of identity. Resolves to the server's warning when
 * ending it would take single sign-on from the account (200), and to undefined
 * otherwise (204). Refused (400) when no administrator would be left able to sign
 * in, and (409) on your own account.
 */
export async function setDomainExemption(id: string, exempt: boolean): Promise<string | undefined> {
  const res = await api.put<{ warning?: string } | undefined>(`/admin/users/${seg(id)}/domain-exemption`, { exempt })
  return res.data?.warning
}

export async function deleteUser(id: string): Promise<void> {
  await api.delete(`/admin/users/${seg(id)}`)
}

// ── Groups ───────────────────────────────────────────────────────────────────

export async function listGroups(): Promise<Group[]> {
  const res = await api.get<Group[]>('/admin/groups')
  return res.data
}

export async function createGroup(input: { name: string; description?: string }): Promise<Group> {
  const res = await api.post<Group>('/admin/groups', input)
  return res.data
}

export async function updateGroup(id: string, patch: Partial<Pick<Group, 'name' | 'description' | 'active'>>): Promise<Group> {
  const res = await api.patch<Group>(`/admin/groups/${seg(id)}`, patch)
  return res.data
}

export async function deleteGroup(id: string): Promise<void> {
  await deleteIfPresent(`/admin/groups/${seg(id)}`)
}

export async function listGroupMembers(groupId: string): Promise<AdminUserSummary[]> {
  const res = await api.get<AdminUserSummary[]>(`/admin/groups/${seg(groupId)}/members`)
  return res.data
}

export async function addGroupMember(groupId: string, userId: string): Promise<void> {
  await api.post(`/admin/groups/${seg(groupId)}/members`, { user_id: userId })
}

export async function removeGroupMember(groupId: string, userId: string): Promise<void> {
  await api.delete(`/admin/groups/${seg(groupId)}/members/${seg(userId)}`)
}

export async function addGroupScope(groupId: string, input: { category_id: string; type_id?: string }): Promise<void> {
  await api.post(`/admin/groups/${seg(groupId)}/scopes`, input)
}

export async function removeGroupScope(groupId: string, input: { category_id: string; type_id?: string }): Promise<void> {
  await deleteIfPresent(`/admin/groups/${seg(groupId)}/scopes`, { data: input })
}

// ── Categories ───────────────────────────────────────────────────────────────

export async function listCategories(): Promise<Category[]> {
  const res = await api.get<Category[]>('/admin/categories')
  return res.data
}

export async function createCategory(input: { name: string; description?: string; sort_order?: number }): Promise<Category> {
  const res = await api.post<Category>('/admin/categories', input)
  return res.data
}

export async function updateCategory(id: string, patch: { name?: string; description?: string; sort_order?: number; active?: boolean }): Promise<Category> {
  const res = await api.patch<Category>(`/admin/categories/${seg(id)}`, patch)
  return res.data
}

export async function deleteCategory(id: string): Promise<void> {
  await deleteIfPresent(`/admin/categories/${seg(id)}`)
}

export async function listTypes(categoryId: string): Promise<TicketType[]> {
  const res = await api.get<TicketType[]>(`/admin/categories/${seg(categoryId)}/types`)
  return res.data
}

export async function createType(categoryId: string, input: { name: string; description?: string; sort_order?: number }): Promise<TicketType> {
  const res = await api.post<TicketType>(`/admin/categories/${seg(categoryId)}/types`, input)
  return res.data
}

export async function updateType(categoryId: string, typeId: string, patch: { name?: string; description?: string; sort_order?: number; active?: boolean }): Promise<TicketType> {
  const res = await api.patch<TicketType>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}`, patch)
  return res.data
}

export async function deleteType(categoryId: string, typeId: string): Promise<void> {
  await deleteIfPresent(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}`)
}

export async function listItems(categoryId: string, typeId: string): Promise<TicketItem[]> {
  const res = await api.get<TicketItem[]>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items`)
  return res.data
}

export async function createItem(
  categoryId: string,
  typeId: string,
  input: { name: string; description?: string; sort_order?: number }
): Promise<TicketItem> {
  const res = await api.post<TicketItem>(
    `/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items`,
    input
  )
  return res.data
}

export async function updateItem(categoryId: string, typeId: string, itemId: string, patch: { name?: string; description?: string; sort_order?: number; active?: boolean }): Promise<TicketItem> {
  const res = await api.patch<TicketItem>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items/${seg(itemId)}`, patch)
  return res.data
}

export async function deleteItem(categoryId: string, typeId: string, itemId: string): Promise<void> {
  await deleteIfPresent(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items/${seg(itemId)}`)
}

// ── Statuses ─────────────────────────────────────────────────────────────────

export async function listStatuses(): Promise<Status[]> {
  const res = await api.get<Status[]>('/statuses')
  return res.data
}

export async function createStatus(input: { name: string; sort_order?: number; color?: string }): Promise<Status> {
  const res = await api.post<Status>('/admin/statuses', input)
  return res.data
}

export async function updateStatus(id: string, patch: { name?: string; sort_order?: number; color?: string; active?: boolean }): Promise<Status> {
  const res = await api.patch<Status>(`/admin/statuses/${seg(id)}`, patch)
  return res.data
}

export async function deleteStatus(id: string): Promise<void> {
  await api.delete(`/admin/statuses/${seg(id)}`)
}

// ── SAML ─────────────────────────────────────────────────────────────────────

export interface SAMLConfig {
  configured: boolean
  metadata_url: string
  // The IdP metadata as pasted, returned as stored (it is public data). Empty
  // when the metadata is given by URL or not at all.
  metadata_xml: string
  // The service-provider certificate, public: what an identity provider that
  // wants it is given. The private key is never returned by any endpoint. The
  // server makes the pair when the IdP metadata is first saved.
  cert_pem: string
  // When the stored certificate expires; null when none is stored.
  cert_not_after: string | null
  // True for a certificate the server generated, false for an uploaded one (and
  // when none is stored).
  cert_generated: boolean
  // What to give the identity provider: the Entity ID and the ACS URL, built
  // from the server's base URL.
  sp_metadata_url: string
  sp_acs_url: string
  // An administrator has said that the provider, as configured now, refuses
  // unsigned sign-in requests. Absent from a server that predates it.
  idp_requires_signed?: boolean
  /** The entity ID of the provider that is loaded, or empty. */
  provider?: string
  links?: SSOLinks[]
}

/** How many accounts are linked at one identity provider. */
export interface SSOLinks {
  provider: string
  accounts: number
}

/**
 * Clears every link to an identity provider that is no longer in use. Asks for a
 * password, a passkey or an authenticator code every time. `kept` names the
 * administrators left linked because they have no password.
 */
export async function clearSSOLinks(protocol: 'saml' | 'oidc', provider: string): Promise<{ cleared: number; kept: string[] }> {
  const res = await api.delete<{ cleared: number; kept: string[] }>(`/admin/${seg(protocol)}/links`, { params: { provider }, _localProof: true })
  return res.data
}

// A save that keeps a renamed provider's links asks as clearing them does.
const keepLinksProof = (input: { keep_links_from?: string }) => (input.keep_links_from ? [{ _localProof: true }] : [])

export async function getSAMLConfig(): Promise<SAMLConfig> {
  const res = await api.get<SAMLConfig>('/admin/saml')
  return res.data
}

// Each field is optional on purpose, not just individually falsy-safe: the
// backend now distinguishes "omitted" (keep the stored value) from "sent as
// an explicit empty string" (clear it) — see #300. key_pem in particular is
// never round-tripped by getSAMLConfig (the server never returns a private
// key at all), so a caller must genuinely leave it out to preserve the
// stored key rather than send back the blank the form started with.
//
// metadata_url and metadata_xml are alternatives (#461): the server refuses a
// save that would leave both set, so the source the admin did not choose is
// sent as "" rather than left out.
//
// cert_pem and key_pem are sent together or not at all, and only when the
// administrator replaces the generated pair with their own. regenerate_cert
// replaces the pair with a newly generated one and is sent alone, and so is
// idp_requires_signed (the confirmation above; false withdraws it).
export async function saveSAMLConfig(input: {
  metadata_url?: string
  metadata_xml?: string
  cert_pem?: string
  key_pem?: string
  regenerate_cert?: boolean
  idp_requires_signed?: boolean
  keep_links_from?: string
}): Promise<{ warning?: string }> {
  const res = await api.put<{ warning?: string }>('/admin/saml', input, ...keepLinksProof(input))
  return res.data ?? {}
}


// ── OIDC ─────────────────────────────────────────────────────────────────────

export interface OIDCConfig {
  enabled: boolean
  issuer_url: string
  client_id: string
  client_secret: string
  /** The callback URL in use: the stored one, or the default from BASE_URL. */
  redirect_url: string
  configured: boolean
  /** A provider built from the saved settings is loaded. Absent from a server that predates it. */
  live?: boolean
  links?: SSOLinks[]
}

export async function getOIDCConfig(): Promise<OIDCConfig> {
  const res = await api.get<OIDCConfig>('/admin/oidc')
  return res.data
}

export async function saveOIDCConfig(input: {
  enabled: boolean
  issuer_url: string
  client_id: string
  client_secret: string
  // The provider being replaced, when it is the same one under a new name.
  keep_links_from?: string
}): Promise<{ warning?: string }> {
  const res = await api.put<{ warning?: string }>('/admin/oidc', input, ...keepLinksProof(input))
  return res.data ?? {}
}

// ── Logo ─────────────────────────────────────────────────────────────────────

export async function uploadLogo(file: File): Promise<{ url: string }> {
  const form = new FormData()
  form.append('logo', file)
  const res = await api.post<{ url: string }>('/admin/settings/logo', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  })
  return res.data
}

export async function deleteLogo(): Promise<void> {
  await api.delete('/admin/settings/logo')
}

// ── Site icon (#708) ─────────────────────────────────────────────────────────

/** One file the server generated from the uploaded icon, in the order it lists them. */
export interface SiteIconFile {
  name: string
  /** Public, versioned and immutable: the address the previews load. */
  url: string
  /** Pixel sides inside the file: [16, 32, 48] for the .ico, one number otherwise. */
  sizes: number[]
  bytes: number
}

export interface SiteIconStatus {
  /** False until an administrator uploads one; the built-in icon is used then. */
  set: boolean
  /** "#rrggbb": fills the transparent parts of the home screen icons. */
  background: string
  version: string
  source_size: number
  updated_at: string | null
  files: SiteIconFile[]
}

export async function getSiteIcon(): Promise<SiteIconStatus> {
  const res = await api.get<SiteIconStatus>('/admin/settings/icon')
  return res.data
}

export async function uploadSiteIcon(file: File, background: string): Promise<SiteIconStatus> {
  const form = new FormData()
  form.append('icon', file)
  form.append('background', background)
  const res = await api.post<SiteIconStatus>('/admin/settings/icon', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  })
  return res.data
}

export async function setSiteIconBackground(background: string): Promise<SiteIconStatus> {
  const res = await api.patch<SiteIconStatus>('/admin/settings/icon', { background })
  return res.data
}

export async function deleteSiteIcon(): Promise<void> {
  await api.delete('/admin/settings/icon')
}

// ── Settings ─────────────────────────────────────────────────────────────────

export async function getSettings(): Promise<Record<string, unknown>> {
  const res = await api.get<Record<string, unknown>>('/admin/settings')
  return res.data
}

/**
 * A save can succeed with something the administrator should read: the server
 * answers 200 {"warning"} instead of 204 (an SSO setting that locks people out,
 * or ticket scope turned on while an OAuth client has no group, #420).
 */
export async function updateSettings(patch: Record<string, unknown>): Promise<{ warning?: string }> {
  const res = await api.patch<{ warning?: string } | undefined>('/admin/settings', patch)
  return { warning: res.data?.warning }
}

// ── API Keys ─────────────────────────────────────────────────────────────────

/** The scope catalogue, or with role the scopes a key owned by that role may carry. */
export async function listScopes(role?: 'admin' | 'staff'): Promise<ScopeInfo[]> {
  const res = role
    ? await api.get<ScopeInfo[]>('/admin/scopes', { params: { role } })
    : await api.get<ScopeInfo[]>('/admin/scopes')
  return res.data
}

export async function listOAuthClients(): Promise<OAuthClient[]> {
  const res = await api.get<OAuthClient[]>('/admin/oauth-clients')
  return res.data
}

export async function createOAuthClient(input: {
  name: string
  scopes: string[]
}): Promise<{ client_id: string; client_secret: string; name: string }> {
  const res = await api.post<{ client_id: string; client_secret: string; name: string }>(
    '/admin/oauth-clients',
    input,
  )
  return res.data
}

/** Replaces the client's secret at once; the old one and every token issued under it stop working (#622). */
export async function rotateOAuthClientSecret(id: string): Promise<{ id: string; client_id: string; client_secret: string }> {
  const res = await api.post<{ id: string; client_id: string; client_secret: string }>(
    `/admin/oauth-clients/${seg(id)}/rotate-secret`,
  )
  return res.data
}

export async function deleteOAuthClient(id: string): Promise<void> {
  await deleteIfPresent(`/admin/oauth-clients/${seg(id)}`)
}

export async function listAPIKeys(): Promise<APIKey[]> {
  const res = await api.get<APIKey[]>('/admin/api-keys')
  return res.data
}

export async function createAPIKey(input: {
  name: string
  scopes?: string[]
  expires_at?: string
  // Issue the key for this account instead of the caller (#450).
  user_id?: string
}): Promise<{ id: string; name: string; token: string }> {
  const res = await api.post<{ id: string; name: string; token: string }>('/admin/api-keys', input)
  return res.data
}

export async function deleteAPIKey(id: string): Promise<void> {
  await deleteIfPresent(`/admin/api-keys/${seg(id)}`)
}

// ── Tags (admin) ──────────────────────────────────────────────────────────────

export async function listAllTags(): Promise<Tag[]> {
  const res = await api.get<Tag[]>('/admin/tags')
  return res.data
}

export async function createTag(name: string): Promise<Tag> {
  const res = await api.post<Tag>('/admin/tags', { name })
  return res.data
}

export async function deleteTag(id: string): Promise<void> {
  await api.delete(`/admin/tags/${seg(id)}`)
}

export async function restoreTag(id: string): Promise<void> {
  await api.post(`/admin/tags/${seg(id)}/restore`)
}

// ── Canned responses (admin) ──────────────────────────────────────────────────

export async function listCannedResponses(): Promise<CannedResponse[]> {
  const res = await api.get<CannedResponse[]>('/admin/canned-responses')
  return res.data
}

export async function createCannedResponse(input: {
  name: string
  body: string
  category_id?: string | null
  type_id?: string | null
  sort_order?: number
}): Promise<CannedResponse> {
  const res = await api.post<CannedResponse>('/admin/canned-responses', input)
  return res.data
}

export async function updateCannedResponse(id: string, patch: {
  name: string
  body: string
  category_id?: string | null
  type_id?: string | null
  sort_order?: number
}): Promise<CannedResponse> {
  const res = await api.patch<CannedResponse>(`/admin/canned-responses/${seg(id)}`, patch)
  return res.data
}

export async function deleteCannedResponse(id: string): Promise<void> {
  await api.delete(`/admin/canned-responses/${seg(id)}`)
}

// ── Webhooks ─────────────────────────────────────────────────────────────────

export async function listWebhooks(): Promise<WebhookConfig[]> {
  const res = await api.get<WebhookConfig[]>('/admin/webhooks')
  return res.data
}

// What a message layout may hold and each chat format's defaults (#697).
export async function getWebhookMessageFields(): Promise<WebhookMessageFields> {
  const res = await api.get<WebhookMessageFields>('/admin/webhooks/message-fields')
  return res.data
}

export async function createWebhook(input: {
  url: string
  events?: string[]
  secret?: string
  payload_format?: WebhookPayloadFormat
  enabled?: boolean
  filter?: WebhookFilter
  message_layouts?: WebhookMessageLayouts
}): Promise<WebhookConfig> {
  const res = await api.post<WebhookConfig>('/admin/webhooks', input)
  return res.data
}

export async function updateWebhook(
  id: string,
  patch: Partial<Pick<WebhookConfig, 'url' | 'events' | 'enabled' | 'payload_format' | 'filter' | 'message_layouts'>> & {
    // Write-only: sent to replace the stored secret, never returned.
    secret?: string
  }
): Promise<WebhookConfig> {
  const res = await api.patch<WebhookConfig>(`/admin/webhooks/${seg(id)}`, patch)
  return res.data
}

/** Clears a paused hook's link to the API key that made it, so it fires again. */
export async function reapproveWebhook(id: string): Promise<void> {
  await api.post(`/admin/webhooks/${seg(id)}/reapprove`)
}

export async function deleteWebhook(id: string): Promise<void> {
  await api.delete(`/admin/webhooks/${seg(id)}`)
}

export async function listWebhookDeliveries(id: string): Promise<WebhookDeliveryRecord[]> {
  const res = await api.get<WebhookDeliveryRecord[]>(`/admin/webhooks/${seg(id)}/deliveries`)
  return res.data
}

// Queues the delivery's event again as a new delivery; the server answers 202.
export async function redeliverWebhook(id: string, deliveryId: string): Promise<void> {
  await api.post(`/admin/webhooks/${seg(id)}/deliveries/${seg(deliveryId)}/redeliver`)
}

// ── Custom field definitions ──────────────────────────────────────────────────

export async function listFieldDefs(): Promise<FieldDef[]> {
  const res = await api.get<FieldDef[]>('/admin/custom-fields')
  return res.data
}

export async function createFieldDef(input: {
  name: string
  field_type: string
  options?: string[]
  sort_order?: number
  // A limit on a value below the type's (text and text area only).
  max_length?: number
  // Keep the field from everyone but staff (#603). Sent only when chosen.
  staff_only?: boolean
  // Staff edit it until the ticket is first resolved, administrators only after (#603). Sent only when chosen.
  locked_once_resolved?: boolean
}): Promise<FieldDef> {
  const res = await api.post<FieldDef>('/admin/custom-fields', input)
  return res.data
}

export async function updateFieldDef(
  id: string,
  patch: Partial<Pick<FieldDef, 'name' | 'field_type' | 'options' | 'retired_options' | 'sort_order' | 'active' | 'staff_only' | 'locked_once_resolved'>> & {
    // A number sets the field's own limit, null removes it.
    max_length?: number | null
  }
): Promise<FieldDef> {
  const res = await api.patch<FieldDef>(`/admin/custom-fields/${seg(id)}`, patch)
  return res.data
}

// Every place the field is attached, in tree order.
export async function listFieldPlacements(id: string): Promise<FieldPlacement[]> {
  const res = await api.get<FieldPlacement[]>(`/admin/custom-fields/${seg(id)}/assignments`)
  return res.data
}

// How many tickets hold a value for the field, and for each of its options.
export async function getFieldUsage(id: string): Promise<FieldUsage> {
  const res = await api.get<FieldUsage>(`/admin/custom-fields/${seg(id)}/usage`)
  return res.data
}

// `ids` must name every field definition, active and inactive, exactly once.
export async function reorderFieldDefs(ids: string[]): Promise<FieldDef[]> {
  const res = await api.put<FieldDef[]>('/admin/custom-fields/order', { field_def_ids: ids })
  return res.data
}

// ── Custom field assignments (CTI-level) ──────────────────────────────────────

export async function listCategoryAssignments(categoryId: string): Promise<Assignment[]> {
  const res = await api.get<Assignment[]>(`/admin/categories/${seg(categoryId)}/fields`)
  return res.data
}

export async function listTypeAssignments(categoryId: string, typeId: string): Promise<Assignment[]> {
  const res = await api.get<Assignment[]>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/fields`)
  return res.data
}

export async function listItemAssignments(categoryId: string, typeId: string, itemId: string): Promise<Assignment[]> {
  const res = await api.get<Assignment[]>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items/${seg(itemId)}/fields`)
  return res.data
}

export async function createCategoryAssignment(
  categoryId: string,
  input: { field_def_id: string; sort_order?: number; visible_on_new?: boolean; required_on_new?: boolean }
): Promise<Assignment> {
  const res = await api.post<Assignment>(`/admin/categories/${seg(categoryId)}/fields`, input)
  return res.data
}

export async function createTypeAssignment(
  categoryId: string,
  typeId: string,
  input: { field_def_id: string; sort_order?: number; visible_on_new?: boolean; required_on_new?: boolean }
): Promise<Assignment> {
  const res = await api.post<Assignment>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/fields`, input)
  return res.data
}

export async function createItemAssignment(
  categoryId: string,
  typeId: string,
  itemId: string,
  input: { field_def_id: string; sort_order?: number; visible_on_new?: boolean; required_on_new?: boolean }
): Promise<Assignment> {
  const res = await api.post<Assignment>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items/${seg(itemId)}/fields`, input)
  return res.data
}

export async function updateCategoryAssignment(
  categoryId: string,
  assignmentId: string,
  // visible_to_guests is for a category's own attachment only: the server
  // refuses it on a type or an item (#627).
  patch: { sort_order?: number; visible_on_new?: boolean; required_on_new?: boolean; visible_to_guests?: boolean; required_to_resolve?: boolean }
): Promise<Assignment> {
  const res = await api.patch<Assignment>(`/admin/categories/${seg(categoryId)}/fields/${seg(assignmentId)}`, patch)
  return res.data
}

export async function updateTypeAssignment(
  categoryId: string,
  typeId: string,
  assignmentId: string,
  patch: { sort_order?: number; visible_on_new?: boolean; required_on_new?: boolean; required_to_resolve?: boolean }
): Promise<Assignment> {
  const res = await api.patch<Assignment>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/fields/${seg(assignmentId)}`, patch)
  return res.data
}

export async function updateItemAssignment(
  categoryId: string,
  typeId: string,
  itemId: string,
  assignmentId: string,
  patch: { sort_order?: number; visible_on_new?: boolean; required_on_new?: boolean; required_to_resolve?: boolean }
): Promise<Assignment> {
  const res = await api.patch<Assignment>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items/${seg(itemId)}/fields/${seg(assignmentId)}`, patch)
  return res.data
}

export async function deleteCategoryAssignment(categoryId: string, assignmentId: string): Promise<void> {
  await deleteIfPresent(`/admin/categories/${seg(categoryId)}/fields/${seg(assignmentId)}`)
}

export async function deleteTypeAssignment(categoryId: string, typeId: string, assignmentId: string): Promise<void> {
  await deleteIfPresent(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/fields/${seg(assignmentId)}`)
}

export async function deleteItemAssignment(categoryId: string, typeId: string, itemId: string, assignmentId: string): Promise<void> {
  await deleteIfPresent(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/items/${seg(itemId)}/fields/${seg(assignmentId)}`)
}

// ── CTI group scope (read from CTI perspective) ───────────────────────────────

export async function listGroupsForCategory(categoryId: string): Promise<Group[]> {
  const res = await api.get<Group[]>(`/admin/categories/${seg(categoryId)}/groups`)
  return res.data
}

export async function listGroupsForType(categoryId: string, typeId: string): Promise<Group[]> {
  const res = await api.get<Group[]>(`/admin/categories/${seg(categoryId)}/types/${seg(typeId)}/groups`)
  return res.data
}

// ── SLA Policies ──────────────────────────────────────────────────────────────

export async function listSLAPolicies(): Promise<SLAPolicy[]> {
  const res = await api.get<SLAPolicy[]>('/admin/sla/policies')
  return res.data
}

export async function createSLAPolicy(input: {
  name: string
  priority?: string
  category_id?: string
  response_target_min: number
  resolution_target_min: number
}): Promise<SLAPolicy> {
  const res = await api.post<SLAPolicy>('/admin/sla/policies', input)
  return res.data
}

export async function updateSLAPolicy(
  id: string,
  patch: {
    name?: string
    priority?: string
    clear_priority?: boolean
    category_id?: string
    clear_category?: boolean
    response_target_min?: number
    resolution_target_min?: number
  }
): Promise<SLAPolicy> {
  const res = await api.patch<SLAPolicy>(`/admin/sla/policies/${seg(id)}`, patch)
  return res.data
}

export async function deleteSLAPolicy(id: string): Promise<void> {
  await api.delete(`/admin/sla/policies/${seg(id)}`)
}

// ── Security warnings ────────────────────────────────────────────────────────

export interface SecurityWarnings {
  /** Security settings whose stored value cannot be decoded, each with what is
   *  enforced until it is saved again (null where the setting refuses).
   *  Optional so that older fixtures read as healthy. */
  unreadable_settings?: { key: string; value: unknown; saveable: boolean }[]

  /** Names of env vars still set to a shipped example value. Names only. */
  insecure_secrets: string[]

  /**
   * What the malware scanner is actually doing, as opposed to what the
   * configuration says it should — a live reachability check, not a cached
   * belief. See handleGetSecurityWarnings / scanStatus on the backend.
   */
  attachment_scanning: AttachmentScanningWarning

  /**
   * Whether uploads can be stored (#458). Optional only so older fixtures and
   * a server that predates the field read as healthy.
   */
  attachment_storage?: { writable: boolean; problem: string }

  /**
   * Names of OAuth clients that see no tickets because ticket scope is on and
   * their service user is in no group (#420). Optional so a server that
   * predates it reads as none.
   */
  oauth_clients_without_groups?: string[]

  /**
   * The configured reopen target status has been deactivated, so reopened
   * tickets go to New instead. Optional so an older server reads as healthy.
   */
  reopen_target?: { inactive: boolean; name?: string }

  /**
   * Whether passkeys can be used (#494). They cannot when BASE_URL is an IP
   * address, a single-label host or non-ASCII. Optional so a server that
   * predates the field reads as fine.
   */
  passkeys?: {
    available: boolean
    reason: string
    /**
     * Roles whose passkey requirement (#616) is paused because passkeys are
     * unavailable: they sign in with an authenticator code until BASE_URL is
     * fixed. Optional so a server that predates it reads as none.
     */
    suspended_roles?: string[]
  }

  /**
   * Whether email can be sent and is being delivered (#455, #456). Optional so
   * older fixtures and a server that predates it read as healthy.
   */
  email?: EmailWarning

  /**
   * The live SAML IdP signing certificate is expired or expires within 30 days
   * (#619). Absent when it is fine or SAML is not loaded. An expired one fails
   * every SAML sign-in.
   */
  saml_idp_certificate?: { expires_at: string; expired: boolean }

  /**
   * The hourly refresh of the SAML IdP metadata cannot run or declined what it
   * fetched (#619). `http_url`: the metadata URL is not https, so it is never
   * refreshed. `entity_id_changed`: the refreshed metadata names another
   * entity and was not applied. `new_certificate`: the identity provider
   * published a signing certificate that is not trusted yet; `new_certificates`
   * carries each one's SHA-256 fingerprint and expiry, to compare with the
   * provider's, and an administrator must re-save the SAML settings to trust it.
   * `metadata_invalid`: the refreshed metadata has a signing certificate that
   * cannot be read (or none), so it was not applied.
   * Absent otherwise.
   */
  saml_metadata_refresh?: {
    problem: 'http_url' | 'entity_id_changed' | 'new_certificate' | 'metadata_invalid'
    new_certificates?: { sha256: string; expires_at: string }[]
  }

  /**
   * OIDC is enabled and its stored issuer is not https (a 1.2 install's): it
   * keeps loading, with the discovery document, the client secret and the
   * sign-in code in the clear. Absent otherwise.
   */
  oidc_issuer_http?: { problem: 'http_url' }

  /**
   * OIDC is enabled and a stored redirect URL is not the one BASE_URL gives, so
   * sign-in sends people back to the old address. Both are the administrator's
   * own values: render them as text. Absent otherwise.
   */
  oidc_redirect_url_differs?: { stored: string; expected: string }

  /**
   * "Require SAML for staff and users" is on while SAML is not loaded, so they
   * cannot sign in (administrators keep password and OIDC sign-in). Present only while
   * that is true, so it clears with no restart. `incomplete`: the IdP metadata,
   * the certificate or the private key is not saved. `not_loaded`: all are
   * saved and SAML is still not running (the stored metadata URL did not load at
   * start-up or at the last reload, or the pair is unusable).
   */
  saml_required_not_loaded?: { reason: 'incomplete' | 'not_loaded' }

  /** SAML is loaded and its sign-in requests are not signed (saml_sign_requests). */
  saml_requests_unsigned?: boolean

  /** Requests are signed, and nobody has confirmed that the provider requires it. */
  saml_signed_unconfirmed?: boolean

  /**
   * A stable release newer than the one running, found by the opt-in update
   * check (#170). Absent when none was found or the check is off.
   */
  update?: { current: string; latest: string; url: string }

  /**
   * Browser requests the origin guard refused in the last 24 hours (at most
   * five, kept in memory since the server started). What was received, not
   * verified: render it as text only. Absent from a server that predates it.
   */
  origin_refused?: RefusedOrigin[]

  /** Webhooks whose signing secret is under 16 characters. Absent from a server that predates it. */
  webhook_short_secret?: ShortSecretWebhook[]

  /**
   * "Let people connect AI assistants" is on while BASE_URL is no longer one an
   * assistant can be sent to. Optional so a server that predates it reads
   * as healthy.
   */
  mcp_connections_need_https?: boolean

  /**
   * OAuth requests arrive from a private or loopback address while
   * TRUSTED_PROXIES is empty and BASE_URL is not loopback: behind a proxy, every
   * rate limit then counts the proxy as one caller. Optional as above.
   */
  trusted_proxies_unset?: boolean

  /**
   * What this process's start found about the stored secrets (sealed under
   * SESSION_SECRET). Names and counts only. Optional so a server that predates
   * it reads as healthy.
   */
  secrets_at_rest?: SecretsAtRest
}

export interface SecretsAtRest {
  /** The key this process started under. Empty when the start check did not run. */
  key_id: string
  /** Stored secrets found in clear at the start and sealed then. */
  plaintext: number
  /** Locations of stored secrets that do not open under this SESSION_SECRET. */
  unreadable: string[]
  /** How many of unreadable are authenticator-app (TOTP) secrets. */
  unreadable_totp_accounts: number
}

export interface EmailWarning {
  /** Mail is sent now: set up, and the switch is on. */
  enabled: boolean
  /** Which of SMTP_HOST and SMTP_FROM is unset. Empty when the settings source is used. */
  missing: string[]
  /** Where the mail server comes from. */
  source?: 'environment' | 'settings' | 'none'
  /** The sending switch is off (#872). */
  switched_off?: boolean
  /** A feature that emails the person is on although email is off. */
  signup_without_email: boolean
  guest_submission_without_email: boolean
  /** Email is retrying after an error, or failed within the last day. */
  failing: boolean
  failing_count: number
  /** Newest error, email addresses already replaced by [address]. */
  last_error: string
  /**
   * Edited email templates that no longer work with this release (#158). Mail
   * that uses one fails until it is fixed or reverted. Optional so a server
   * that predates the editor reads as healthy.
   */
  broken_templates?: BrokenEmailTemplate[]
  /** Ticket and welcome mail that was given up on and can be sent again. */
  failed_count?: number
}

export interface RefusedOrigin {
  /** An origin (`scheme://host[:port]`) for kind `origin`, or `cross-site` / `same-site` for `fetch_site`. */
  received: string
  kind: 'origin' | 'fetch_site'
  count: number
  last: string
}

export interface ShortSecretWebhook {
  id: string
  host: string
}

export interface BrokenEmailTemplate {
  name: string
  label: string
  reason: string
  /** When it was last saved: with the name, what makes a new breakage show again after a Hide. */
  updated_at: string
}

export interface AttachmentScanningWarning {
  /** off, required or permissive. */
  policy: string
  /** Whether a scanner address is configured at all. */
  configured: boolean
  /** The answer to a live ping just now. */
  reachable: boolean
  /** Plain-English sentence for what is happening to uploads right now. */
  effect: string
  /** An administrator saved a valid scan policy (as opposed to a derived default). */
  policy_explicit: boolean
  /**
   * Scanning is off by default rather than by choice: no policy saved, no
   * scanner address anywhere, and attachments already stored (#459).
   */
  stale_off: boolean
}

/**
 * What the post-upgrade wizard needs that the settings dump does not carry, and
 * what the Authentication settings page counts (S1): the accounts that hold an
 * authenticator app or a passkey, by role. All three roles are always present.
 */
export interface PostUpgrade {
  old_password_accounts: number
  factor_holders: Record<'admin' | 'staff' | 'user', number>
}

export async function getPostUpgrade(): Promise<PostUpgrade> {
  const res = await api.get<PostUpgrade>('/admin/post-upgrade')
  return res.data
}

/** Queues again the ticket and welcome mail that was given up on. */
export async function resendFailedEmail(): Promise<{ queued: number }> {
  const res = await api.post<{ queued: number }>('/admin/email/resend-failed')
  return res.data
}

export type SMTPSecurity = 'auto' | 'starttls' | 'tls' | 'none'
export interface SMTPConfig { host: string; port: number; user: string; from: string; security: SMTPSecurity }
/** password: left out keeps the saved one, '' removes it. */
export interface SMTPDraft extends SMTPConfig { password?: string }
export interface SMTPView {   // enabled = the switch; on = mail is sent now
  source: 'environment' | 'settings' | 'none'; enabled: boolean; on: boolean; configured: boolean
  config: SMTPConfig; password_set: boolean; password_unreadable: boolean
  environment: { claims: boolean; missing: string[]; ignored: string[] }
  stored: { host: string | null; password_set: boolean }; stored_overridden: boolean
}
export interface SMTPTestResult {
  ok: boolean; stage: 'connect' | 'tls' | 'auth' | 'mail_from' | 'rcpt' | 'data' | 'done'
  tls: 'implicit' | 'starttls' | 'none'; authenticated: boolean; code: number | null; message: string
}

export async function getSMTP(): Promise<SMTPView> {
  const res = await api.get<SMTPView>('/admin/email/smtp')
  return res.data
}

export async function saveSMTP(d: SMTPDraft): Promise<SMTPView> {
  const res = await api.put<SMTPView>('/admin/email/smtp', d)
  return res.data
}

export async function removeSMTP(): Promise<SMTPView> {
  const res = await api.delete<SMTPView>('/admin/email/smtp')
  return res.data
}

export async function setSending(enabled: boolean): Promise<SMTPView> {
  const res = await api.put<SMTPView>('/admin/email/sending', { enabled })
  return res.data
}

/** draft: the form as it stands, when it was edited. Left out, the saved settings are tested. */
export async function testSMTP(to: string, draft?: SMTPDraft): Promise<SMTPTestResult> {
  const res = await api.post<SMTPTestResult>('/admin/email/smtp/test', { to, draft })
  return res.data
}

/** Admin-only. Not on the public /site payload, by design. */
export async function getSecurityWarnings(): Promise<SecurityWarnings> {
  const res = await api.get<SecurityWarnings>('/admin/security-warnings')
  return res.data
}

/**
 * How the security warnings are read, for every page that reads them (the
 * banner and the dashboard's health card, #675): one key, so one request and
 * one scanner ping between them.
 */
export const securityWarningsQuery = {
  queryKey: ['security-warnings'],
  queryFn: getSecurityWarnings,
  staleTime: 5 * 60 * 1000,
  // A fixed problem must stop showing within seconds of the admin coming back
  // to the tab, not after the stale window. Focus and expand are the only
  // extra requests, which keeps the rate low.
  refetchOnWindowFocus: 'always' as const,
  retry: false,
}

/**
 * The people work can be given to: id and display name only.
 *
 * Staff-readable, unlike `listUsers`, which is `/admin/users` and answers 403
 * to anybody who is not an administrator. That is why this exists: the
 * assignee picker was empty for every staff member and no colleague's name
 * could be resolved on a ticket, because the only list the page knew about
 * was one staff cannot read.
 */
export interface AssignableStaff {
  id: string
  display_name: string
  /**
   * False for somebody still here who cannot be given work — suspended, or
   * moved to a reporting role.
   *
   * Their name is still in the list on purpose. A ticket already assigned to
   * them has to show who has it, and filtering them out made the page call a
   * suspended colleague a former staff member, which is a claim about
   * somebody having left that was not true.
   */
  assignable: boolean
}

export async function listAssignableStaff(): Promise<AssignableStaff[]> {
  const res = await api.get<AssignableStaff[]>('/staff')
  return res.data
}

// ── Admin-wide audit view (#129) ────────────────────────────────────────────

export interface AdminAuditFilters {
  entity_type?: string
  action?: string
  actor_id?: string
  from?: string // RFC3339
  to?: string // RFC3339
  q?: string
  exclude_action?: string[] // sent repeated: exclude_action=a&exclude_action=b
  limit?: number
  offset?: number
}

export async function listAdminAudit(filters: AdminAuditFilters): Promise<AdminAuditListResponse> {
  const res = await api.get<AdminAuditListResponse>('/admin/audit', {
    params: filters,
    // Repeated keys, not exclude_action[]=a: that is what the server reads.
    paramsSerializer: { indexes: null },
  })
  return res.data
}

// ── Email templates (#158) ────────────────────────────────────────────────────

export type EmailTemplateGroup = 'requester' | 'staff' | 'account' | 'shared'

export interface EmailTemplateSummary {
  name: string
  label: string
  group: EmailTemplateGroup
  /** The shared header and footer: a body and no subject. */
  shell: boolean
  customised: boolean
  /** The template has an HTML part, so its mail is multipart. */
  has_html?: boolean
  broken: boolean
  updated_at: string | null
  updated_by_name: string
}

export interface EmailTemplateDetail extends EmailTemplateSummary {
  subject: string
  body: string
  default_subject: string
  default_body: string
  /** The optional HTML part; empty means the mail is plain text. There is no default HTML. */
  html?: string
  /** The variable that must be printed outside any {{if}}; empty for the header and footer. */
  required: string
  variables: { name: string; description: string }[]
  /** Why the saved version cannot be sent, when `broken`. */
  broken_reason?: string
  max_body_bytes: number
  max_subject_bytes: number
  max_html_bytes?: number
}

/** One reason a draft is refused. line and col are 0 when it has no place in the text. */
export interface EmailTemplateProblem {
  field: 'subject' | 'body' | 'html'
  line: number
  col: number
  message: string
}

export interface EmailTemplatePreview {
  valid: boolean
  errors: EmailTemplateProblem[]
  subject?: string
  body?: string
  /** The rendered HTML part, with the saved header and footer; absent when the draft has none. */
  html?: string
  /** The draft is fine but the saved header or footer cannot render. */
  preview_error?: string
}

export interface EmailTemplateDraft {
  subject: string
  body: string
  /** Always sent, "" for none: an absent key leaves the stored HTML unchanged. */
  html?: string
}

export async function listEmailTemplates(): Promise<EmailTemplateSummary[]> {
  const res = await api.get<EmailTemplateSummary[]>('/admin/email-templates')
  return res.data
}

export async function getEmailTemplate(name: string): Promise<EmailTemplateDetail> {
  const res = await api.get<EmailTemplateDetail>(`/admin/email-templates/${seg(name)}`)
  return res.data
}

/** The server validates again whatever the editor checked: a refusal is 400 invalid_template. */
export async function saveEmailTemplate(name: string, draft: EmailTemplateDraft): Promise<EmailTemplateDetail> {
  const res = await api.put<EmailTemplateDetail>(`/admin/email-templates/${seg(name)}`, draft)
  return res.data
}

/** Back to the shipped text. The edited text stays in the audit log. */
export async function revertEmailTemplate(name: string): Promise<void> {
  await api.delete(`/admin/email-templates/${seg(name)}`)
}

/** Validates a draft and renders it with sample data. Sends and stores nothing. */
export async function previewEmailTemplate(name: string, draft: EmailTemplateDraft): Promise<EmailTemplatePreview> {
  const res = await api.post<EmailTemplatePreview>(`/admin/email-templates/${seg(name)}/preview`, draft)
  return res.data
}

/** Mails the draft to the signed-in administrator's own address and nowhere else. */
export async function testEmailTemplate(name: string, draft: EmailTemplateDraft): Promise<void> {
  await api.post(`/admin/email-templates/${seg(name)}/test`, draft)
}

/** The per-field problems in a 400 invalid_template, or none for any other error. */
export function emailTemplateProblems(err: unknown): EmailTemplateProblem[] {
  const data = (err as { response?: { data?: { error?: { code?: string; errors?: EmailTemplateProblem[] } } } })?.response?.data
  return data?.error?.code === 'invalid_template' ? (data.error.errors ?? []) : []
}

// ── CSV user import (#876) ───────────────────────────────────────────────────

export type ImportRole = 'user' | 'staff'
export type ImportMode = 'generate' | 'none'
export type ImportResult = 'created' | 'exists' | 'error'

/** The most rows the server takes in one confirm call. */
export const IMPORT_CHUNK_ROWS = 25

export interface ImportPreviewRow {
  line: number
  email: string
  display_name: string
  /** Empty when the row's role is refused. */
  role: ImportRole | ''
  result: ImportResult
  reason_code: string
  reason: string
  replaces_deleted: boolean
}

export interface ImportPreview {
  import_id: string
  rows: ImportPreviewRow[]
  password_modes: Record<ImportMode, { available: boolean; why: string }>
  email_enabled: boolean
}

export interface ImportConfirm {
  import_id: string
  password_mode: ImportMode
  notify: boolean
  rows: { line: number; email: string; display_name: string; role: string }[]
}

/** One entry per row that ran. A row that was sent and is not here was not attempted. */
export interface ImportConfirmRow {
  line: number
  result: ImportResult
  reason: string
  replaces_deleted: boolean
}

export async function previewUserImport(file: File, defaultRole: ImportRole): Promise<ImportPreview> {
  const res = await api.post<ImportPreview>('/admin/users/import/preview', file, {
    params: { default_role: defaultRole },
    headers: { 'Content-Type': 'text/csv' },
  })
  return res.data
}

export async function confirmUserImport(body: ImportConfirm): Promise<ImportConfirmRow[]> {
  const res = await api.post<{ rows: ImportConfirmRow[] }>('/admin/users/import', body)
  return res.data.rows
}
