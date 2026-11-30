package capability

import "strings"

// RouteCaps is, for every route the router serves, the capabilities a request to
// it exercises: what the parity matrix reads to say who may call it and what the
// answer may carry. A key is "METHOD /api/v1/path", the spelling of routePolicy
// ("GET /health" included), or the same with "#variant" after it for the route
// called a particular way (a body, a query: the variants DESIGN's matrix names).
// A query variant is spelled as the matrix names it, "#?scope=all".
//
// The FIRST capability of a key is its door: it decides who is let through, by
// the table's cell for the caller's persona. Any further capability says what
// the answer carries (the staff view of a ticket, the internal notes in a
// thread) or which further rule the request meets (the text default). For a
// variant, the capability the variant exercises comes first; the route's own
// door is not repeated, since every variant passes through it.
//
// A route's machine scope is not here: routePolicy owns it, and tests hold the
// two together (TestCapability_RouteCapsAgreeWithRoutePolicy). Nor is the
// step-up a route asks for.
var RouteCaps = map[string][]Cap{
	// ---- Public: no credential is asked for
	"GET /health":                               {PublicSite},
	"GET /api/v1/site":                          {PublicSite},
	"GET /api/v1/logo":                          {PublicSite},
	"GET /api/v1/branding/icons/{file}":         {PublicSite},
	"GET /api/v1/branding/manifest.webmanifest": {PublicSite},
	"GET /api/v1/setup/status":                  {SetupStatus},
	"POST /api/v1/setup":                        {SetupRun},
	"POST /api/v1/auth/local/login":             {AuthSignIn},
	"POST /api/v1/auth/forgot-password":         {AuthSignIn},
	"POST /api/v1/auth/reset-password":          {AuthSignIn},
	"POST /api/v1/auth/signup":                  {AuthSignIn},
	"GET /api/v1/auth/signup/status":            {AuthSignIn},
	"GET /api/v1/auth/verify-email":             {AuthSignIn},
	"POST /api/v1/auth/verify-email":            {AuthSignIn},
	"GET /api/v1/auth/providers":                {AuthSignIn},
	"GET /api/v1/auth/oidc/login":               {AuthSignIn},
	"GET /api/v1/auth/oidc/callback":            {AuthSignIn},
	"GET /api/v1/auth/saml/login":               {AuthSignIn},
	"POST /api/v1/auth/saml/acs":                {AuthSignIn},
	"GET /api/v1/auth/saml/complete":            {AuthSignIn},
	"GET /api/v1/auth/saml/metadata":            {AuthSignIn},
	"POST /api/v1/auth/local/logout":            {AuthSignOut},
	"POST /api/v1/auth/local/mfa/verify":        {AuthSecondFactor},
	"POST /api/v1/auth/local/passkey/start":     {AuthSecondFactor},
	"POST /api/v1/auth/local/passkey/finish":    {AuthSecondFactor},
	"POST /api/v1/auth/oauth/token":             {AuthOAuthToken},

	// ---- The guest form and the guest link
	"POST /api/v1/guest/tickets":     {TicketCreate, TicketCreateType, TicketCreateItem, TicketCreatePriority, FieldsValuesAtCreate},
	"GET /api/v1/guest/fields":       {FieldsForm},
	"POST /api/v1/guest/resend":      {GuestResend},
	"GET /api/v1/guest/ticket":       {TicketRead},
	"POST /api/v1/guest/replies":     {TicketReplyPublic, TicketReplyInternal},
	"POST /api/v1/guest/follow-up":   {TicketFollowUp},
	"POST /api/v1/guest/attachments": {TicketAttach},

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
	"PATCH /api/v1/me/appearance":              {AccountAppearance},
	"PATCH /api/v1/me/email-preferences":       {AccountEmailPreferences},

	// ---- Reference data and lists every signed-in caller reads
	"GET /api/v1/categories":                                    {CatalogueCategories},
	"GET /api/v1/categories#archived":                           {CatalogueArchived},
	"GET /api/v1/categories/{id}/types":                         {CatalogueTypes},
	"GET /api/v1/categories/{id}/types#archived":                {CatalogueArchived},
	"GET /api/v1/categories/{id}/types/{typeId}/items":          {CatalogueItems},
	"GET /api/v1/categories/{id}/types/{typeId}/items#archived": {CatalogueArchived},
	"GET /api/v1/statuses":                                      {StatusesCounts},
	"GET /api/v1/dashboard":                                     {Dashboard},
	"GET /api/v1/reports/kpi":                                   {ReportsKPI},
	"GET /api/v1/staff":                                         {PeopleStaffList},
	"GET /api/v1/groups":                                        {GroupsList},
	"GET /api/v1/tags":                                          {TagsList},
	"GET /api/v1/users/lookup":                                  {PeopleLookup},
	"GET /api/v1/tickets/fields":                                {FieldsForm},

	// ---- Tickets
	"GET /api/v1/tickets":                                         {ListOwn, ListDefaultScope, ListPaging},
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
	"PATCH /api/v1/tickets/{id}":                                  {TicketStatus, TicketAssign, TicketPriority, TicketReclassify},
	"PATCH /api/v1/tickets/{id}#status":                           {TicketStatus},
	"PATCH /api/v1/tickets/{id}#assignee":                         {TicketAssign},
	"PATCH /api/v1/tickets/{id}#clear_assignee":                   {TicketAssign},
	"PATCH /api/v1/tickets/{id}#priority":                         {TicketPriority},
	"PATCH /api/v1/tickets/{id}#cti":                              {TicketReclassify},
	"GET /api/v1/tickets/{id}/replies":                            {TicketRead, TicketInternalNotesRead},
	"POST /api/v1/tickets/{id}/replies":                           {TicketReplyPublic, TextDefaultFormat},
	"POST /api/v1/tickets/{id}/replies#public":                    {TicketReplyPublic},
	"POST /api/v1/tickets/{id}/replies#internal":                  {TicketReplyInternal},
	"POST /api/v1/tickets/{id}/replies#silent":                    {TicketReplySilent},
	"POST /api/v1/tickets/{id}/resolve":                           {TicketResolve},
	"POST /api/v1/tickets/{id}/close":                             {TicketClose},
	"POST /api/v1/tickets/{id}/reopen":                            {TicketReopenClosed},
	"POST /api/v1/tickets/{id}/follow-up":                         {TicketFollowUp},
	"GET /api/v1/tickets/{id}/links":                              {TicketLinksRead},
	"POST /api/v1/tickets/{id}/links":                             {TicketLinksWrite},
	"POST /api/v1/tickets/{id}/links#resolve_as_duplicate":        {TicketLinksWrite, TicketResolve},
	"DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}":     {TicketLinksWrite},
	"GET /api/v1/tickets/{id}/history":                            {TicketHistory},
	"GET /api/v1/tickets/{id}/audit":                              {TicketAudit},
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
	"GET /api/v1/admin/audit":                                                                  {AdminAudit},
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
	"GET /api/v1/admin/oidc":                                                                   {AdminSettingsRead},
	"PUT /api/v1/admin/oidc":                                                                   {AdminSSOWrite},
	"GET /api/v1/admin/plugins":                                                                {AdminOther},
	"POST /api/v1/admin/plugins":                                                               {AdminOtherSession},
	"DELETE /api/v1/admin/plugins/{id}":                                                        {AdminOther},
	"PATCH /api/v1/admin/plugins/{id}":                                                         {AdminOther},
	"GET /api/v1/admin/post-upgrade":                                                           {AdminSettingsRead},
	"GET /api/v1/admin/saml":                                                                   {AdminSettingsRead},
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
	"DELETE /api/v1/admin/users/{id}":                                                          {AdminUsersWrite},
	"GET /api/v1/admin/users/{id}":                                                             {AdminUsers},
	"PATCH /api/v1/admin/users/{id}":                                                           {AdminUsersWrite},
	"GET /api/v1/admin/users/{id}/passkeys":                                                    {AdminOtherSession},
	"DELETE /api/v1/admin/users/{id}/passkeys/{credId}":                                        {AdminUsersWrite},
	"POST /api/v1/admin/users/{id}/password":                                                   {AdminUsersWrite},
	"GET /api/v1/admin/webhooks":                                                               {AdminWebhooksRead},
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
// that is not one.
func ReachOf(key string) (Reach, bool) {
	caps, ok := RouteCaps[key]
	if !ok || len(caps) == 0 {
		return Reach{}, false
	}
	rules, ok := table[caps[0]]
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

// EveryPersona is the Persona of an Exception that holds for all of them.
const EveryPersona Persona = -1

// GateState is one setting's state in a run: open or closed, as GateOpen says it
// for the persona the Exception is about.
type GateState struct {
	Gate string
	Open bool
}

// Condition is when an Exception holds: every GateState true in the run (by
// GateOpen, for the Exception's persona; for EveryPersona, for any), and State,
// the part that is not a setting, spelled in words for the fixture to arrange
// ("the ticket is Closed"). The zero Condition holds always.
type Condition struct {
	Gates []GateState
	State string
}

// Exception is a place where a door's answer departs from what the capability's
// cell says, declared with its reason so that the matrix's leak guard reads it
// as a fact and not as a leak. A cell that refuses and a door that answers 2xx
// with a warning is one; so is a gated cell whose door says 409, and an input
// refusal where the cell says yes.
//
// Answer is a class the door ADDITIONALLY may answer, in the run and for the
// caller the Exception names (its persona, Machine, and When): it never replaces
// what the cell says and is never the one answer a caller must get. A caller
// the cell lets through may still get the cell's own answer, and one the cell
// refuses may still get the refusal; the guard reads the Exception as one more
// permitted class and nothing more. Outside When it has no say.
type Exception struct {
	Route   string    // a RouteCaps key, variant included
	Cap     Cap       // the capability whose cell the answer departs from; one the key exercises
	Persona Persona   // whose cell, or EveryPersona
	Machine bool      // only when the caller is a machine credential
	When    Condition // in which run, and in which state of the object, it holds
	Answer  string    // the class also permitted, in the golden's class spelling ("2xx", "409:ticket_closed")
	Why     string
}

// Holds is whether the Exception's gates all read as it says in the run named by
// profile, for persona p (an Exception about one persona holds for no other).
func (e Exception) Holds(profile string, p Persona) bool {
	if e.Persona != EveryPersona && e.Persona != p {
		return false
	}
	for _, g := range e.When.Gates {
		if GateOpen(profile, g.Gate, p) != g.Open {
			return false
		}
	}
	return true
}

// Quirk is a difference in what a route's body says, which is not a departure of
// class: every caller the cell lets through is let through and every caller it
// refuses is refused. It is declared so that a golden that differs from what the
// cell would lead one to expect is read as a fact and not as a leak.
type Quirk struct {
	Route string // a RouteCaps key
	Cap   Cap    // the capability whose cell it is a quirk of
	Why   string
}

// Quirks is every one.
var Quirks = []Quirk{
	{"GET /api/v1/guest/fields", FieldsForm,
		"every caller is answered as the guest form's viewer (guestFormViewer), whatever credential it carries: a requester or a staff credential gets the guest's list of fields, not its own. The cells of the other personas are not read on this route; the body is the same for them all"},
}

// Exceptions is every one, none undeclared. (R.5, R.6, R.8, R.4.)
var Exceptions = []Exception{
	{Route: "POST /api/v1/tickets#priority", Cap: TicketCreatePriority, Persona: Requester, Answer: "2xx",
		Why: "a requester may not set a priority: it is not applied and the answer reports it under warnings (reason not_offered). The cell is a refusal; the door is not"},
	{Route: "POST /api/v1/tickets#item", Cap: TicketCreateItem, Persona: Requester, Answer: "2xx",
		When: Condition{Gates: []GateState{{"users_show_items", false}}},
		Why:  "with users_show_items off an item is not applied and the answer reports it under warnings (reason not_offered), where the gated cell would refuse"},
	{Route: "POST /api/v1/tickets/{id}/replies#silent", Cap: TicketReplySilent, Persona: Requester, Answer: "2xx",
		Why: "a requester's notify_customer false is not honoured: the reply is stored with notify_customer true and the answer carries warnings (field notify_customer, reason not_offered)"},
	{Route: "POST /api/v1/guest/tickets", Cap: TicketCreatePriority, Persona: Guest, Answer: "2xx",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", true}}},
		Why:  "the guest form's priority is accepted and ignored (D7): the ticket is filed without it"},
	{Route: "POST /api/v1/guest/tickets", Cap: TicketCreateType, Persona: Guest, Answer: "2xx",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", true}, {"guests_show_types", false}}},
		Why:  "with guests_show_types off a guest's type_id is accepted and ignored (D7)"},
	{Route: "POST /api/v1/guest/tickets", Cap: TicketCreateItem, Persona: Guest, Answer: "2xx",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", true}, {"guests_show_items", false}}},
		Why:  "with guests_show_items off a guest's item_id is accepted and ignored (D7)"},
	{Route: "POST /api/v1/guest/replies", Cap: TicketReplyInternal, Persona: Guest, Answer: "2xx",
		When: Condition{Gates: []GateState{{"guest_submission_enabled", true}}},
		Why:  "a guest's internal flag is accepted and ignored (D7): the reply is public"},
	{Route: "POST /api/v1/tickets#phone", Cap: TicketCreatePhone, Persona: Staff, Machine: true, Answer: "400:bad_request",
		Why: "a machine credential may not file by phone: an input refusal with its own words (DC5), not the cell's 403"},
	{Route: "POST /api/v1/tickets#phone", Cap: TicketCreatePhone, Persona: Admin, Machine: true, Answer: "400:bad_request",
		Why: "a machine credential may not file by phone: an input refusal with its own words (DC5), not the cell's 403"},
	{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Staff, Answer: "409:ticket_closed",
		When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is Closed"},
		Why:  "with closed_reopen_policy not admitting staff the handler asks Require, not RequireWith, so the gate is not read where the matrix reads it: the door answers 409 where the cell says 403"},
	{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Admin, Answer: "409:ticket_closed",
		When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is Closed"},
		Why:  "with closed_reopen_policy not admitting administrators the handler asks Require, not RequireWith, so the gate is not read where the matrix reads it: the door answers 409 where the cell says 403"},
	{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Staff, Answer: "409:ticket_not_closed",
		When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is not Closed"},
		Why:  "the handler asks Require, not RequireWith, and Service.Reopen answers a ticket that is not Closed with 409 ticket_not_closed before the policy is read"},
	{Route: "POST /api/v1/tickets/{id}/reopen", Cap: TicketReopenClosed, Persona: Admin, Answer: "409:ticket_not_closed",
		When: Condition{Gates: []GateState{{"closed_reopen_policy", false}}, State: "the ticket is not Closed"},
		Why:  "the handler asks Require, not RequireWith, and Service.Reopen answers a ticket that is not Closed with 409 ticket_not_closed before the policy is read"},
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
}
