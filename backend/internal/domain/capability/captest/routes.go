package captest

import (
	"strings"

	. "github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// RouteCaps is, for every route the router serves, the capabilities a request to
// it exercises: what the parity matrix reads to say who may call it and what the
// answer may carry. A key is "METHOD /api/v1/path", the spelling of routePolicy
// ("GET /health" included), or the same with "#variant" after it for the route
// called a particular way (a body, a query: the variants DESIGN's matrix names).
// A query variant is spelled as the matrix names it, "#?scope=all".
//
// The FIRST capability of a key is its door (Door): it decides who is let
// through, by the table's cell for the caller's persona, and it is the cap whose
// cell a 2xx, a 401 or a 403 is read against. Any further capability (BodyCaps)
// says what the answer carries (the staff view of a ticket, the internal notes in
// a thread, the archived entries of the catalogue, the diff in an audit entry) or
// which further rule the request meets (the text default). A capability that
// only says what an answer carries is never a door, and "archived" is not a
// request: it is a body cap of the three catalogue routes, checked by a canary
// in the answer. For a variant, the capability the variant exercises comes
// first; the route's own door is not repeated, since every variant passes
// through it, and a persona the base key refuses is refused by it first (see
// ReachOf).
//
// A route's machine scope is not here: routePolicy owns it, and tests hold the
// two together (TestCapability_RouteCapsAgreeWithRoutePolicy). Nor is the
// step-up a route asks for.
var RouteCaps = map[string][]Cap{
	// ---- Public: no credential is asked for
	"GET /health":                                {PublicSite},
	"GET /api/v1/site":                           {PublicSite},
	"GET /api/v1/logo":                           {PublicSite},
	"GET /api/v1/branding/icons/{file}":          {PublicSite},
	"GET /api/v1/branding/manifest.webmanifest":  {PublicSite},
	"GET /api/v1/setup/status":                   {SetupStatus},
	"POST /api/v1/setup":                         {SetupRun},
	"POST /api/v1/auth/local/login":              {AuthSignIn},
	"POST /api/v1/auth/forgot-password":          {AuthSignIn},
	"POST /api/v1/auth/reset-password":           {AuthSignIn},
	"POST /api/v1/auth/signup":                   {AuthSignUp},
	"GET /api/v1/auth/signup/status":             {AuthSignIn},
	"GET /api/v1/auth/verify-email":              {AuthSignIn},
	"POST /api/v1/auth/verify-email":             {AuthSignIn},
	"GET /api/v1/auth/providers":                 {AuthSignIn},
	"GET /api/v1/auth/oidc/login":                {AuthSignIn},
	"GET /api/v1/auth/oidc/callback":             {AuthSignIn},
	"GET /api/v1/auth/saml/login":                {AuthSignIn},
	"POST /api/v1/auth/saml/slo":                 {AuthSignIn},
	"POST /api/v1/auth/saml/acs":                 {AuthSignIn},
	"GET /api/v1/auth/saml/complete":             {AuthSignIn},
	"GET /api/v1/auth/saml/metadata":             {AuthSignIn},
	"POST /api/v1/auth/local/logout":             {AuthSignOut},
	"POST /api/v1/auth/local/mfa/verify":         {AuthSecondFactor},
	"POST /api/v1/auth/local/passkey/start":      {AuthSecondFactor},
	"POST /api/v1/auth/local/passkey/finish":     {AuthSecondFactor},
	"POST /api/v1/auth/saml/relink":              {AuthSAMLRelink},
	"POST /api/v1/auth/oauth/token":              {AuthOAuthToken},
	"POST /api/v1/auth/oauth/token#wrong_secret": {AuthOAuthToken},

	// ---- MCP connections: the consent page, and the administrator's view
	"POST /api/v1/connect/request":                          {MCPConnectRequest},
	"POST /api/v1/connect/deny":                             {MCPConnectRequest},
	"POST /api/v1/connect/approve":                          {MCPConnect},
	"GET /api/v1/admin/connections":                         {AdminConnections},
	"DELETE /api/v1/admin/connections":                      {AdminConnections},
	"GET /api/v1/admin/users/{id}/connections":              {AdminConnections},
	"DELETE /api/v1/admin/users/{id}/connections":           {AdminConnections},
	"DELETE /api/v1/admin/users/{id}/connections/{grantId}": {AdminConnections},

	// ---- The guest form and the guest link
	"POST /api/v1/guest/tickets":             {TicketCreate, TicketCreateType, TicketCreateItem, TicketCreatePriority, FieldsValuesAtCreate},
	"POST /api/v1/guest/tickets#priority":    {TicketCreatePriority},
	"POST /api/v1/guest/tickets#type":        {TicketCreateType},
	"POST /api/v1/guest/tickets#item":        {TicketCreateItem},
	"GET /api/v1/guest/fields":               {FieldsForm},
	"POST /api/v1/guest/resend":              {GuestResend},
	"GET /api/v1/guest/ticket":               {TicketRead},
	"POST /api/v1/guest/replies":             {TicketReplyPublic, TicketReplyInternal},
	"POST /api/v1/guest/replies#internal":    {TicketReplyInternal},
	"POST /api/v1/guest/replies#closed":      {TicketReplyPublic},
	"POST /api/v1/guest/replies#expired":     {TicketReplyPublic},
	"POST /api/v1/guest/follow-up":           {TicketFollowUp},
	"POST /api/v1/guest/follow-up#second":    {TicketFollowUp},
	"POST /api/v1/guest/attachments":         {TicketAttach},
	"POST /api/v1/guest/attachments#closed":  {TicketAttach},
	"POST /api/v1/guest/attachments#expired": {TicketAttach},

	// ---- Copy recipients (WP-11): a ticket's copies, and a guest's link to them
	"GET /api/v1/tickets/{id}/ccs":                 {TicketCCsRead, TicketCCsAccountState},
	"POST /api/v1/tickets/{id}/ccs":                {TicketCCsAdd},
	"POST /api/v1/tickets/{id}/ccs#can_reply":      {TicketCCsGrantReply},
	"DELETE /api/v1/tickets/{id}/ccs/{ccId}":       {TicketCCsRemove},
	"DELETE /api/v1/tickets/{id}/ccs/{ccId}#other": {TicketCCsRemove},
	"POST /api/v1/tickets#cc":                      {TicketCreateCC},
	"POST /api/v1/tickets#cc_can_reply":            {TicketCCsGrantReply},
	"GET /api/v1/guest/ccs":                        {TicketCCsRead},
	"POST /api/v1/guest/ccs":                       {TicketCCsAdd},
	"DELETE /api/v1/guest/ccs/{ccId}":              {TicketCCsRemove},
	"DELETE /api/v1/guest/ccs/{ccId}#other":        {TicketCCsRemove},

	// ---- The signed-in person: /me
	"GET /api/v1/me":                           {MeRead},
	"GET /api/v1/me/api-keys":                  {AccountAPIKeysListRevoke},
	"DELETE /api/v1/me/api-keys/{id}":          {AccountAPIKeysListRevoke},
	"GET /api/v1/me/api-keys/scopes":           {AccountAPIKeysScopes},
	"POST /api/v1/me/api-keys":                 {AccountAPIKeysCreate},
	"PATCH /api/v1/me/password":                {AccountSecurity},
	"POST /api/v1/me/mfa/enroll":               {AccountSecurity},
	"POST /api/v1/me/mfa/enroll/confirm":       {AccountSecurity},
	"GET /api/v1/me/passkeys":                  {AccountSecurity},
	"DELETE /api/v1/me/passkeys/{id}":          {AccountSecurity},
	"POST /api/v1/me/passkeys/register/start":  {AccountSecurity},
	"POST /api/v1/me/passkeys/register/finish": {AccountSecurity},
	"POST /api/v1/me/reauth":                   {AccountReauth},
	"POST /api/v1/me/sessions/revoke":          {AccountSessionsRevoke},
	"POST /api/v1/me/cc-link":                  {AccountCCLink},
	"POST /api/v1/me/sessions/end-unverified":  {AccountSecurity},
	"PATCH /api/v1/me/appearance":              {AccountAppearance},
	"PATCH /api/v1/me/email-preferences":       {AccountEmailPreferences},
	"GET /api/v1/me/connections":               {AccountConnections},
	"DELETE /api/v1/me/connections":            {AccountConnections},
	"DELETE /api/v1/me/connections/{id}":       {AccountConnections},

	// ---- Reference data and lists every signed-in caller reads
	"GET /api/v1/categories":                           {CatalogueCategories, CatalogueArchived},
	"GET /api/v1/categories/{id}/types":                {CatalogueTypes, CatalogueArchived},
	"GET /api/v1/categories/{id}/types/{typeId}/items": {CatalogueItems, CatalogueArchived},
	"GET /api/v1/statuses":                             {StatusesCounts},
	"GET /api/v1/dashboard":                            {Dashboard},
	"GET /api/v1/reports/kpi":                          {ReportsKPI},
	"GET /api/v1/staff":                                {PeopleStaffList},
	"GET /api/v1/groups":                               {GroupsList},
	"GET /api/v1/tags":                                 {TagsList},
	"GET /api/v1/users/lookup":                         {PeopleLookup},
	"GET /api/v1/tickets/fields":                       {FieldsForm},

	// ---- Tickets
	"GET /api/v1/tickets":                                         {ListOwn, ListDefaultScope, ListPaging},
	"GET /api/v1/tickets#?scope=visible":                          {ListOwn},
	"GET /api/v1/tickets#?scope=all":                              {ListAll},
	"GET /api/v1/tickets#?scope=unassigned":                       {ListAvailable},
	"GET /api/v1/tickets#?scope=assigned_to_me":                   {ListQueues},
	"GET /api/v1/tickets#?assignee_group_id=other":                {ListGroupNotMember},
	"GET /api/v1/tickets#?requester=x":                            {ListRequesterSearch},
	"GET /api/v1/tickets#?reporter_id=x":                          {ListReporterID},
	"GET /api/v1/tickets#?item_id=":                               {CatalogueItems},
	"GET /api/v1/tickets#?limit=0":                                {ListPaging},
	"GET /api/v1/tickets#?limit=1000":                             {ListPaging},
	"POST /api/v1/tickets":                                        {TicketCreate, TextDefaultFormat},
	"POST /api/v1/tickets#plain":                                  {TicketCreate},
	"POST /api/v1/tickets#priority":                               {TicketCreatePriority},
	"POST /api/v1/tickets#item":                                   {TicketCreateItem, TicketCreateType},
	"POST /api/v1/tickets#on_behalf_id":                           {TicketCreateOnBehalf},
	"POST /api/v1/tickets#on_behalf_email":                        {TicketCreateOnBehalf},
	"POST /api/v1/tickets#phone":                                  {TicketCreatePhone},
	"POST /api/v1/tickets#hidden_field":                           {FieldsValuesAtCreate},
	"GET /api/v1/tickets/{id}":                                    {TicketRead, TicketStaffView},
	"PATCH /api/v1/tickets/{id}":                                  {TicketRead},
	"PATCH /api/v1/tickets/{id}#status":                           {TicketStatus},
	"PATCH /api/v1/tickets/{id}#assignee":                         {TicketAssign},
	"PATCH /api/v1/tickets/{id}#clear_assignee":                   {TicketAssign},
	"PATCH /api/v1/tickets/{id}#priority":                         {TicketPriority},
	"PATCH /api/v1/tickets/{id}#cti":                              {TicketReclassify},
	"PUT /api/v1/tickets/{id}/requester":                          {TicketRequester},
	"GET /api/v1/tickets/{id}/replies":                            {TicketRead, TicketInternalNotesRead},
	"POST /api/v1/tickets/{id}/replies":                           {TicketReplyPublic, TextDefaultFormat},
	"POST /api/v1/tickets/{id}/replies#public":                    {TicketReplyPublic},
	"POST /api/v1/tickets/{id}/replies#internal":                  {TicketReplyInternal},
	"POST /api/v1/tickets/{id}/replies#silent":                    {TicketReplySilent},
	"POST /api/v1/tickets/{id}/resolve":                           {TicketResolve},
	"POST /api/v1/tickets/{id}/close":                             {TicketClose},
	"POST /api/v1/tickets/{id}/reopen":                            {TicketReopenClosed},
	"POST /api/v1/tickets/{id}/replies#closed":                    {TicketReplyPublic},
	"POST /api/v1/tickets/{id}/replies#expired":                   {TicketReplyPublic},
	"POST /api/v1/tickets/{id}/follow-up":                         {TicketFollowUp},
	"POST /api/v1/tickets/{id}/follow-up#second":                  {TicketFollowUp},
	"GET /api/v1/tickets/{id}/links":                              {TicketLinksRead},
	"POST /api/v1/tickets/{id}/links":                             {TicketLinksWrite},
	"POST /api/v1/tickets/{id}/links#resolve_as_duplicate":        {TicketLinksWrite, TicketResolve},
	"POST /api/v1/tickets/{id}/links#target_out":                  {TicketLinksWrite},
	"DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}":     {TicketLinksWrite},
	"GET /api/v1/tickets/{id}/history":                            {TicketHistory, AuditRequesterNames},
	"GET /api/v1/tickets/{id}/audit":                              {TicketAudit, TicketAuditDiff, TicketAuditFollow, AuditRequesterNames},
	"GET /api/v1/tickets/{id}/tags":                               {TicketTags},
	"POST /api/v1/tickets/{id}/tags":                              {TicketTags},
	"DELETE /api/v1/tickets/{id}/tags/{tagId}":                    {TicketTags},
	"GET /api/v1/tickets/{id}/followers":                          {TicketFollowersRead},
	"PUT /api/v1/tickets/{id}/follow":                             {TicketFollow},
	"DELETE /api/v1/tickets/{id}/follow":                          {TicketFollow},
	"PUT /api/v1/tickets/{id}/followers/{userId}":                 {TicketFollowersWrite},
	"DELETE /api/v1/tickets/{id}/followers/{userId}":              {TicketFollowersWrite},
	"GET /api/v1/tickets/{id}/canned-responses":                   {TicketCannedResponses},
	"GET /api/v1/tickets/{id}/attachments":                        {TicketAttachmentsRead},
	"GET /api/v1/tickets/{id}/attachments/{attachId}":             {TicketAttachmentsRead},
	"POST /api/v1/tickets/{id}/attachments":                       {TicketAttach},
	"POST /api/v1/tickets/{id}/attachments#closed":                {TicketAttach},
	"POST /api/v1/tickets/{id}/attachments#expired":               {TicketAttach},
	"POST /api/v1/tickets/{id}/attachments/{attachId}/reputation": {TicketReputationRecheck},
	"GET /api/v1/tickets/{id}/custom-fields":                      {FieldsValuesRead},
	"PUT /api/v1/tickets/{id}/custom-fields":                      {FieldsValuesWrite},
	"PUT /api/v1/tickets/{id}/custom-fields#form_field":           {FieldsValuesWrite},
	"PUT /api/v1/tickets/{id}/custom-fields#hidden_field":         {FieldsValuesWrite},
	"PUT /api/v1/tickets/{id}/custom-fields#non_field":            {FieldsValuesWrite},

	// ---- Administration (admins only)
	"GET /api/v1/admin/api-keys":                                                               {AdminCredentials},
	"POST /api/v1/admin/api-keys":                                                              {AdminCredentialsSession},
	"DELETE /api/v1/admin/api-keys/{id}":                                                       {AdminCredentials},
	"DELETE /api/v1/admin/api-keys/{id}#other_key":                                             {AdminCredentialsSession},
	"GET /api/v1/admin/audit":                                                                  {AdminAudit, AuditRequesterNames},
	"GET /api/v1/admin/canned-responses":                                                       {AdminOther},
	"POST /api/v1/admin/canned-responses":                                                      {AdminOther},
	"DELETE /api/v1/admin/canned-responses/{id}":                                               {AdminOther},
	"PATCH /api/v1/admin/canned-responses/{id}":                                                {AdminOther},
	"GET /api/v1/admin/categories":                                                             {AdminOther},
	"POST /api/v1/admin/categories":                                                            {AdminOther},
	"DELETE /api/v1/admin/categories/{id}":                                                     {AdminOther},
	"GET /api/v1/admin/categories/{id}":                                                        {AdminOther},
	"PATCH /api/v1/admin/categories/{id}":                                                      {AdminOther},
	"GET /api/v1/admin/categories/{id}/fields":                                                 {AdminOther},
	"POST /api/v1/admin/categories/{id}/fields":                                                {AdminOther},
	"DELETE /api/v1/admin/categories/{id}/fields/{assignmentId}":                               {AdminOther},
	"PATCH /api/v1/admin/categories/{id}/fields/{assignmentId}":                                {AdminOther},
	"GET /api/v1/admin/categories/{id}/groups":                                                 {AdminOther},
	"GET /api/v1/admin/categories/{id}/types":                                                  {AdminOther},
	"POST /api/v1/admin/categories/{id}/types":                                                 {AdminOther},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}":                                      {AdminOther},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}":                                       {AdminOther},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/fields":                                  {AdminOther},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/fields":                                 {AdminOther},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}":                {AdminOther},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}":                 {AdminOther},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/groups":                                  {AdminOther},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/items":                                   {AdminOther},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/items":                                  {AdminOther},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}":                       {AdminOther},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}":                        {AdminOther},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields":                   {AdminOther},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields":                  {AdminOther},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}": {AdminOther},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}":  {AdminOther},
	"GET /api/v1/admin/custom-fields":                                                          {AdminOther},
	"POST /api/v1/admin/custom-fields":                                                         {AdminOther},
	"PUT /api/v1/admin/custom-fields/order":                                                    {AdminOtherSession},
	"PATCH /api/v1/admin/custom-fields/{id}":                                                   {AdminOther},
	"GET /api/v1/admin/custom-fields/{id}/assignments":                                         {AdminOtherSession},
	"GET /api/v1/admin/custom-fields/{id}/usage":                                               {AdminOtherSession},
	"POST /api/v1/admin/email/resend-failed":                                                   {AdminOtherSession},
	"GET /api/v1/admin/email/smtp":                                                             {AdminOtherSession},
	"PUT /api/v1/admin/email/smtp":                                                             {AdminOtherSession},
	"DELETE /api/v1/admin/email/smtp":                                                          {AdminOtherSession},
	"PUT /api/v1/admin/email/sending":                                                          {AdminOtherSession},
	"POST /api/v1/admin/email/smtp/test":                                                       {AdminOtherSession},
	"GET /api/v1/admin/email-templates":                                                        {AdminOtherSession},
	"DELETE /api/v1/admin/email-templates/{name}":                                              {AdminOtherSession},
	"GET /api/v1/admin/email-templates/{name}":                                                 {AdminOtherSession},
	"PUT /api/v1/admin/email-templates/{name}":                                                 {AdminOtherSession},
	"POST /api/v1/admin/email-templates/{name}/preview":                                        {AdminOtherSession},
	"POST /api/v1/admin/email-templates/{name}/test":                                           {AdminOtherSession},
	"GET /api/v1/admin/groups":                                                                 {AdminOther},
	"POST /api/v1/admin/groups":                                                                {AdminOther},
	"DELETE /api/v1/admin/groups/{id}":                                                         {AdminOther},
	"GET /api/v1/admin/groups/{id}":                                                            {AdminOther},
	"PATCH /api/v1/admin/groups/{id}":                                                          {AdminOther},
	"GET /api/v1/admin/groups/{id}/members":                                                    {AdminOther},
	"POST /api/v1/admin/groups/{id}/members":                                                   {AdminOtherSession},
	"DELETE /api/v1/admin/groups/{id}/members/{userId}":                                        {AdminOtherSession},
	"DELETE /api/v1/admin/groups/{id}/scopes":                                                  {AdminOtherSession},
	"GET /api/v1/admin/groups/{id}/scopes":                                                     {AdminOther},
	"POST /api/v1/admin/groups/{id}/scopes":                                                    {AdminOtherSession},
	"GET /api/v1/admin/oauth-clients":                                                          {AdminCredentials},
	"POST /api/v1/admin/oauth-clients":                                                         {AdminCredentialsSession},
	"DELETE /api/v1/admin/oauth-clients/{id}":                                                  {AdminCredentialsSession},
	"POST /api/v1/admin/oauth-clients/{id}/rotate-secret":                                      {AdminCredentialsSession},
	"GET /api/v1/admin/oidc":                                                                   {AdminSSORead},
	"DELETE /api/v1/admin/oidc/links":                                                          {AdminSSOWrite},
	"DELETE /api/v1/admin/saml/links":                                                          {AdminSSOWrite},
	"PUT /api/v1/admin/oidc":                                                                   {AdminSSOWrite},
	"GET /api/v1/admin/plugins":                                                                {AdminOther},
	"POST /api/v1/admin/plugins":                                                               {AdminOtherSession},
	"DELETE /api/v1/admin/plugins/{id}":                                                        {AdminOther},
	"PATCH /api/v1/admin/plugins/{id}":                                                         {AdminOther},
	"GET /api/v1/admin/post-upgrade":                                                           {AdminSettingsRead},
	"GET /api/v1/admin/saml":                                                                   {AdminSSORead},
	"PUT /api/v1/admin/saml":                                                                   {AdminSSOWrite},
	"GET /api/v1/admin/scopes":                                                                 {AdminCredentials},
	"GET /api/v1/admin/security-warnings":                                                      {AdminSettingsRead},
	"GET /api/v1/admin/settings":                                                               {AdminSettingsRead},
	"PATCH /api/v1/admin/settings":                                                             {AdminSettingsWrite},
	"DELETE /api/v1/admin/settings/icon":                                                       {AdminSettingsWrite},
	"GET /api/v1/admin/settings/icon":                                                          {AdminSettingsRead},
	"PATCH /api/v1/admin/settings/icon":                                                        {AdminSettingsWrite},
	"POST /api/v1/admin/settings/icon":                                                         {AdminSettingsWrite},
	"DELETE /api/v1/admin/settings/logo":                                                       {AdminSettingsWrite},
	"POST /api/v1/admin/settings/logo":                                                         {AdminSettingsWrite},
	"GET /api/v1/admin/settings/policy":                                                        {AdminSettingsRead},
	"GET /api/v1/admin/sla/policies":                                                           {AdminOther},
	"POST /api/v1/admin/sla/policies":                                                          {AdminOther},
	"DELETE /api/v1/admin/sla/policies/{id}":                                                   {AdminOther},
	"PATCH /api/v1/admin/sla/policies/{id}":                                                    {AdminOther},
	"GET /api/v1/admin/statuses":                                                               {AdminSettingsRead},
	"POST /api/v1/admin/statuses":                                                              {AdminSettingsWrite},
	"DELETE /api/v1/admin/statuses/{id}":                                                       {AdminSettingsWrite},
	"PATCH /api/v1/admin/statuses/{id}":                                                        {AdminSettingsWrite},
	"GET /api/v1/admin/tags":                                                                   {AdminOther},
	"POST /api/v1/admin/tags":                                                                  {AdminOther},
	"DELETE /api/v1/admin/tags/{id}":                                                           {AdminOther},
	"POST /api/v1/admin/tags/{id}/restore":                                                     {AdminOther},
	"GET /api/v1/admin/users":                                                                  {AdminUsers},
	"POST /api/v1/admin/users":                                                                 {AdminUsersWrite},
	"POST /api/v1/admin/users/import":                                                          {AdminUsersWrite},
	"POST /api/v1/admin/users/import/preview":                                                  {AdminUsersWrite},
	"DELETE /api/v1/admin/users/{id}":                                                          {AdminUsersWrite},
	"GET /api/v1/admin/users/{id}":                                                             {AdminUsers},
	"PATCH /api/v1/admin/users/{id}":                                                           {AdminUsersWrite},
	"GET /api/v1/admin/users/{id}/passkeys":                                                    {AdminOtherSession},
	"DELETE /api/v1/admin/users/{id}/passkeys/{credId}":                                        {AdminUsersWrite},
	"DELETE /api/v1/admin/users/{id}/sso-binding":                                              {AdminUsersWrite},
	"PUT /api/v1/admin/users/{id}/domain-exemption":                                            {AdminUsersWrite},
	"POST /api/v1/admin/users/{id}/password":                                                   {AdminUsersWrite},
	"GET /api/v1/admin/webhooks":                                                               {AdminWebhooksRead},
	"GET /api/v1/admin/webhooks/message-fields":                                                {AdminWebhooksRead},
	"POST /api/v1/admin/webhooks":                                                              {AdminWebhooksCreate},
	"DELETE /api/v1/admin/webhooks/{id}":                                                       {AdminWebhooksDelete},
	"PATCH /api/v1/admin/webhooks/{id}":                                                        {AdminWebhooksUpdate},
	"GET /api/v1/admin/webhooks/{id}/deliveries":                                               {AdminWebhooksRead},
	"POST /api/v1/admin/webhooks/{id}/deliveries/{delivery}/redeliver":                         {AdminWebhooksRedeliver},
	"POST /api/v1/admin/webhooks/{id}/reapprove":                                               {AdminWebhooksReapprove},
	"GET /api/v1/admin/audit#?via=bogus":                                                       {AdminAudit},
	"GET /api/v1/admin/audit#?credential_id=x":                                                 {AdminAudit},
}

// AnonymousAs is the persona a caller with no credential is read as on a public
// route whose door capability is written for the guest. POST /guest/tickets and
// GET /guest/fields are called with no credential (there is no viewer on them:
// the guest form's caller is built inside the handler), while ticket.create and
// fields.form give the Anonymous column no door and the Guest column Y.
var AnonymousAs = map[string]Persona{
	"POST /api/v1/guest/tickets": Guest,
	"GET /api/v1/guest/fields":   Guest,
}

// SplitKey is a RouteCaps key's route and variant: "POST /api/v1/tickets#phone"
// is "POST /api/v1/tickets" and "phone". A key with no variant has "" for it.
func SplitKey(key string) (route, variant string) {
	route, variant, _ = strings.Cut(key, "#")
	return route, variant
}

// Door is the capability that is a key's door: the first of its caps.
func Door(key string) (Cap, bool) {
	caps, ok := RouteCaps[key]
	if !ok || len(caps) == 0 {
		return "", false
	}
	return caps[0], true
}

// BodyCaps is a key's capabilities after the door: what the answer carries, or
// the further rules the request meets. They never decide whether the request is
// let through. A matrix checks them with a canary in the answer, not with a
// status.
func BodyCaps(key string) []Cap {
	caps, ok := RouteCaps[key]
	if !ok || len(caps) < 2 {
		return nil
	}
	return caps[1:]
}

// ObjectChecked is whether a request to the key meets the ticket check
// (requireTicketAccess) before its handler: every route under
// /api/v1/tickets/{id}. The check is the router's, applied to the whole subtree
// and not to a cap, so it is derived from the path and never from a cell.
//
// The model: a persona's cell says what the persona may do to a ticket it can
// open (Own, InScope and the object check are what "can open" means); it does
// not say whether this ticket is one it can open. So for an ObjectChecked key,
// a caller who cannot open the ticket (staff out of scope, a requester who is
// neither the reporter nor a CC) is answered OutOfReach whatever the key's door
// says, after the route's role and scope middleware (a caller without the role
// or the key scope is refused by those first) and before the handler's own
// refusals. Which ticket a caller cannot open is the fixture's: staff are out of
// scope only while ticket_scope_enforced is on (the scope_on run). For a key
// that is not ObjectChecked there is no "out": a list is narrowed to what the
// caller may see, and a guest route is opened or refused by its link token.
func ObjectChecked(key string) bool {
	route, _ := SplitKey(key)
	_, path, ok := strings.Cut(route, " ")
	if !ok {
		return false
	}
	rest, under := strings.CutPrefix(path, "/api/v1/tickets/{id}")
	return under && (rest == "" || strings.HasPrefix(rest, "/"))
}

// OutOfReach is the answer a caller who cannot open the ticket gets from an
// ObjectChecked key, in the golden's class spelling; ok is false for a key with
// no ticket check.
func OutOfReach(key string) (answer string, ok bool) {
	if !ObjectChecked(key) {
		return "", false
	}
	return "404:not_found", true
}

// Reach is who a key's door lets in, by the table: one answer per kind of
// credential, true when some persona of that kind has a cell that is not a
// refusal. A SessionOnly cell reaches a session and not a machine credential.
// It is the question the router's own class answers (routePolicy), asked of the
// table, so the two can be held to each other.
type Reach struct {
	Anonymous bool // a caller with no credential, read as AnonymousAs says
	Guest     bool // the holder of a guest link
	Session   bool // a signed-in session (a requester, staff or an administrator)
	Machine   bool // an API key or an OAuth client of one of those roles
}

// ReachOf is the reach of a RouteCaps key's door capability; false for a key
// that is not one. A variant is a request to the route, so it is no wider than
// the route: its reach is its own door's AND its base key's, kind by kind. A
// variant door that lets a caller in (catalogue.items for a guest, say, on
// GET /tickets#?item_id=) says nothing the route does not already say first,
// and the route answers 401 to a caller with no session.
func ReachOf(key string) (Reach, bool) {
	r, ok := reachOfDoor(key)
	if !ok {
		return Reach{}, false
	}
	if route, variant := SplitKey(key); variant != "" {
		base, ok := reachOfDoor(route)
		if !ok {
			return Reach{}, false
		}
		r = Reach{
			Anonymous: r.Anonymous && base.Anonymous,
			Guest:     r.Guest && base.Guest,
			Session:   r.Session && base.Session,
			Machine:   r.Machine && base.Machine,
		}
	}
	return r, true
}

// reachOfDoor is who the key's own first cap lets in, whatever the route does.
func reachOfDoor(key string) (Reach, bool) {
	door, ok := Door(key)
	if !ok {
		return Reach{}, false
	}
	rules, ok := Rows()[door]
	if !ok {
		return Reach{}, false
	}
	open := func(c Cell) bool {
		switch c {
		case Yes, Own, InScope, Gated:
			return true
		}
		return false
	}
	route, _ := SplitKey(key)
	anon := Anonymous
	if p, ok := AnonymousAs[route]; ok {
		anon = p
	}
	r := Reach{Anonymous: open(rules[anon].Cell), Guest: open(rules[Guest].Cell)}
	for _, p := range []Persona{Requester, Staff, Admin} {
		switch c := rules[p].Cell; {
		case open(c):
			r.Session, r.Machine = true, true
		case c == SessionOnly:
			r.Session = true
		}
	}
	return r, true
}

// Profile is the settings one run of the matrix flips (DESIGN's H5.3). The base
// run, with every setting at its shipped default (BaseProfile), runs everything;
// each of these runs the rows its settings gate, every read row of the callers
// with no account or a requester's, and (scope_on) every ticket-reading row of
// the staff callers. Which gates a profile opens is not a field here: GateOpen
// answers it from Sets and the defaults, for a persona.
type Profile struct {
	Name string
	// Sets is the settings the profile changes, key to the JSON the setting
	// holds, in the form PATCH /admin/settings takes it.
	Sets map[string]string
	Why  string
}

// Profiles is every profile. The first nine are the contract's, the next three
// open the staff sub-gates the contract's list left out (a cell that carries a
// gate is checked per profile, and each of these has one), and reopen_admin is
// the one value of closed_reopen_policy at which the staff and the admin cells
// differ.
//
// Two settings the matrix could be thought to owe a profile have none, on purpose:
// mfa_enforced_roles and passkey_required_roles act at sign-in, which the matrix does not do
// (its sessions are minted), and with MFA on and every role listed no row of the routes
// that could react answers differently (TestParityProfiles_MFAAndPasskeyRolesChangeNothingTheMatrixSees):
// a profile of either would repeat the base. audit_mask_requester_names has two, one for
// each view the mask can leave unmasked, and self_signup_enabled has signup_on.
var Profiles = []Profile{
	{"scope_on", map[string]string{"ticket_scope_enforced": "true"},
		"scope enforcement gates no cell: it makes every InScope cell true to its name, so the ticket-reading rows of the staff callers run under it"},
	{"available_staff", map[string]string{"available_queue_roles": `["staff"]`},
		"opens the Available queue to staff"},
	{"guests_on", map[string]string{"guest_submission_enabled": "true"},
		"the guest form, the guest link routes and the public catalogue"},
	{"guests_attach", map[string]string{"guest_submission_enabled": "true", "guest_attachments_enabled": "true"},
		"a guest may attach a file (needs guest submission)"},
	{"guests_types_items", map[string]string{"guest_submission_enabled": "true", "guests_show_types": "true", "guests_show_items": "true"},
		"a guest sees the Type and the Item (both need guest submission, and Items needs Types)"},
	{"users_items", map[string]string{"users_show_items": "true"},
		"a registered requester sees the Item"},
	{"mcp_off", map[string]string{"mcp_enabled": "false"},
		"CLOSES mcp_enabled (it is on by default): every /mcp route answers 404 for every credential; that is not a difference of persona"},
	{"sla_on", map[string]string{"sla_enabled": "true"},
		"SLA gates no cell: it changes what a ticket read carries (sla, on the staff view)"},
	{"reopen_staff", map[string]string{"closed_reopen_policy": `"staff_admin"`},
		"staff and administrators may force-reopen a Closed ticket"},
	{"reopen_admin", map[string]string{"closed_reopen_policy": `"admin"`},
		"only administrators may force-reopen a Closed ticket: the one value at which the staff cell is closed and the admin cell open"},
	{"history_on", map[string]string{"staff_can_view_ticket_change_history": "true"},
		"staff see the field-level diff of an audit entry"},
	{"follow_audit_on", map[string]string{"staff_can_view_follow_audit": "true"},
		"staff see the followed and unfollowed entries"},
	{"staff_keys_on", map[string]string{"staff_can_create_api_keys": "true"},
		"staff may create their own API keys"},
	{"audit_mask_admin_log", map[string]string{"audit_mask_requester_names": `"admin_log"`},
		"the mask covers the admin log only: a requester's name is in the ticket's audit and history (the one value at which the ticket feeds name a requester)"},
	{"audit_mask_ticket_log", map[string]string{"audit_mask_requester_names": `"ticket_log"`},
		"the mask covers the ticket's own logs only: a requester's name is in the admin log"},
	{"cc_on", map[string]string{"ticket_cc_enabled": "true", "guest_submission_enabled": "true", "guest_attachments_enabled": "true", "ticket_cc_attachments_enabled": "true"},
		"copy recipients are on, with full guests: a copy's link works on a guest's ticket and on an account's (WP-11 adds this profile; the other two are WP-13's)"},
	{"cc_guest_only", map[string]string{"ticket_cc_enabled": "true", "guest_cc_enabled": "true"},
		"the third guest position: copy recipients only, with guest submission off (a copy's link works on an account's ticket and not on a guest's). ticket_cc_attachments_enabled is not set, so a copy's upload is refused here, and cc_on sets it (the matrix meets both states)"},
	{"cc_uploads_off", map[string]string{"ticket_cc_enabled": "true", "guest_submission_enabled": "true", "guest_attachments_enabled": "true"},
		"copy recipients and guest uploads on, copy uploads off (ticket_cc_attachments_enabled is not set): the one state in which the copy's upload switch and the guest's differ, so a door that reads the wrong one answers differently here"},
	{"cc_scope_on", map[string]string{"ticket_cc_enabled": "true", "guest_cc_enabled": "true", "ticket_scope_enforced": "true"},
		"a staff member copied outside their scope: the copy switch and Copy recipients only (an account's ticket), with scope enforced, so staff@cc is a copy on the out-of-scope ticket"},
	{"cc_off_position", map[string]string{"ticket_cc_enabled": "true"},
		"the copy switch on in the guest position Off (guest submission and guest copies both off): a copy reaches no ticket, signed in or by its link, and a requester may not copy (S6). It is the only profile in that state"},
	{"connections_on", map[string]string{"mcp_connections_enabled": "true"},
		"people may connect AI assistants with their own account (absent is off, and setup writes it on): the consent page's routes answer, instead of 404 unavailable"},
	{"signup_on", map[string]string{"self_signup_enabled": "true", "open_registration_enabled": "true"},
		"POST /auth/signup takes a request for an account (it answers 403 signup_disabled otherwise), so the accepting path has rows"},
}
