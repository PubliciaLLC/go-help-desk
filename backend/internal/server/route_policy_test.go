package server

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// routePolicy is every route the router serves: who may call it and whether it
// asks for a fresh proof. See docs/DESIGN.md, API hardening -> Routes. The
// H3-H5 capability table reads machine scope from here; do not keep a second.
//
// It is a record of what the router measures, not a second copy of the rules:
// TestRoutePolicy_EveryMachineRouteIsListed runs the same router probe the
// OpenAPI tests run and fails for any difference, in either direction. A route
// added, opened or closed without a row fails the build here.
type routeClass int

const (
	classPublic  routeClass = iota + 1 // no credential asked for
	classGuest                         // a per-ticket guest token
	classSession                       // a signed-in session; every machine credential refused
	classMachine                       // a session, an API key or an OAuth client, by scope
)

func (c routeClass) String() string {
	return [...]string{"?", "public", "guest", "session", "machine"}[c]
}

type stepUp int

const (
	stepUpNone        stepUp = iota
	stepUpAlways             // RequireRecentAuth on the route
	stepUpConditional        // the handler asks, for the bodies that need it
)

func (s stepUp) String() string { return [...]string{"none", "always", "conditional"}[s] }

type routeRule struct {
	class routeClass
	// keyScopes is the smallest set an API key needs. It is empty only for
	// GET /api/v1/me, which admits any credential.
	keyScopes []string
	// oauthScopes is the same for an OAuth client; nil when the client's role
	// is refused, and the empty non-nil slice where it needs none (GET /me).
	oauthScopes []string
	stepUp      stepUp
}

// A key's scopes are what it needs for an id that is not its own. The one
// exception is DELETE /api/v1/admin/api-keys/{id}: an administrator's key
// revokes itself with no scope at all (S-14, RequireResourceUnlessOwnKey), so
// its credentials:write below is the answer for another key's id. The parity
// harness asks the scope question of "#other_key" for that reason
// (paritySelfRevoke).
var routePolicy = map[string]routeRule{
	"GET /api/v1/admin/api-keys":                                                               {class: classMachine, keyScopes: []string{"credentials:read"}},
	"POST /api/v1/admin/api-keys":                                                              {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/api-keys/{id}":                                                       {class: classMachine, keyScopes: []string{"credentials:write"}},
	"GET /api/v1/admin/audit":                                                                  {class: classMachine, keyScopes: []string{"audit:read"}},
	"GET /api/v1/admin/canned-responses":                                                       {class: classMachine, keyScopes: []string{"canned_responses:read"}},
	"POST /api/v1/admin/canned-responses":                                                      {class: classMachine, keyScopes: []string{"canned_responses:write"}},
	"DELETE /api/v1/admin/canned-responses/{id}":                                               {class: classMachine, keyScopes: []string{"canned_responses:write"}},
	"PATCH /api/v1/admin/canned-responses/{id}":                                                {class: classMachine, keyScopes: []string{"canned_responses:write"}},
	"GET /api/v1/admin/categories":                                                             {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/categories":                                                            {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/categories/{id}":                                                     {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/categories/{id}":                                                        {class: classMachine, keyScopes: []string{"categories:read"}},
	"PATCH /api/v1/admin/categories/{id}":                                                      {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/categories/{id}/fields":                                                 {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/categories/{id}/fields":                                                {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/categories/{id}/fields/{assignmentId}":                               {class: classMachine, keyScopes: []string{"categories:write"}},
	"PATCH /api/v1/admin/categories/{id}/fields/{assignmentId}":                                {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/categories/{id}/groups":                                                 {class: classMachine, keyScopes: []string{"categories:read"}},
	"GET /api/v1/admin/categories/{id}/types":                                                  {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/categories/{id}/types":                                                 {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}":                                      {class: classMachine, keyScopes: []string{"categories:write"}},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}":                                       {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/fields":                                  {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/fields":                                 {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}":                {class: classMachine, keyScopes: []string{"categories:write"}},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}":                 {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/groups":                                  {class: classMachine, keyScopes: []string{"categories:read"}},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/items":                                   {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/items":                                  {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}":                       {class: classMachine, keyScopes: []string{"categories:write"}},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}":                        {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields":                   {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields":                  {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}": {class: classMachine, keyScopes: []string{"categories:write"}},
	"PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}":  {class: classMachine, keyScopes: []string{"categories:write"}},
	"DELETE /api/v1/admin/connections":                                                         {class: classSession},
	"GET /api/v1/admin/connections":                                                            {class: classSession},
	"GET /api/v1/admin/custom-fields":                                                          {class: classMachine, keyScopes: []string{"categories:read"}},
	"POST /api/v1/admin/custom-fields":                                                         {class: classMachine, keyScopes: []string{"categories:write"}},
	"PUT /api/v1/admin/custom-fields/order":                                                    {class: classSession},
	"PATCH /api/v1/admin/custom-fields/{id}":                                                   {class: classMachine, keyScopes: []string{"categories:write"}},
	"GET /api/v1/admin/custom-fields/{id}/assignments":                                         {class: classSession},
	"GET /api/v1/admin/custom-fields/{id}/usage":                                               {class: classSession},
	"POST /api/v1/admin/email/resend-failed":                                                   {class: classSession},
	"GET /api/v1/admin/email/smtp":                                                             {class: classSession},
	"PUT /api/v1/admin/email/smtp":                                                             {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/email/smtp":                                                          {class: classSession, stepUp: stepUpAlways},
	"PUT /api/v1/admin/email/sending":                                                          {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/admin/email/smtp/test":                                                       {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/admin/email-templates":                                                        {class: classSession},
	"DELETE /api/v1/admin/email-templates/{name}":                                              {class: classSession},
	"GET /api/v1/admin/email-templates/{name}":                                                 {class: classSession},
	"PUT /api/v1/admin/email-templates/{name}":                                                 {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/admin/email-templates/{name}/preview":                                        {class: classSession},
	"POST /api/v1/admin/email-templates/{name}/test":                                           {class: classSession},
	"GET /api/v1/admin/groups":                                                                 {class: classMachine, keyScopes: []string{"groups:read"}},
	"POST /api/v1/admin/groups":                                                                {class: classMachine, keyScopes: []string{"groups:write"}},
	"DELETE /api/v1/admin/groups/{id}":                                                         {class: classMachine, keyScopes: []string{"groups:write"}},
	"GET /api/v1/admin/groups/{id}":                                                            {class: classMachine, keyScopes: []string{"groups:read"}},
	"PATCH /api/v1/admin/groups/{id}":                                                          {class: classMachine, keyScopes: []string{"groups:write"}},
	"GET /api/v1/admin/groups/{id}/members":                                                    {class: classMachine, keyScopes: []string{"groups:read"}},
	"POST /api/v1/admin/groups/{id}/members":                                                   {class: classSession},
	"DELETE /api/v1/admin/groups/{id}/members/{userId}":                                        {class: classSession},
	"DELETE /api/v1/admin/groups/{id}/scopes":                                                  {class: classSession},
	"GET /api/v1/admin/groups/{id}/scopes":                                                     {class: classMachine, keyScopes: []string{"groups:read"}},
	"POST /api/v1/admin/groups/{id}/scopes":                                                    {class: classSession},
	"GET /api/v1/admin/oauth-clients":                                                          {class: classMachine, keyScopes: []string{"credentials:read"}},
	"POST /api/v1/admin/oauth-clients":                                                         {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/oauth-clients/{id}":                                                  {class: classSession},
	"POST /api/v1/admin/oauth-clients/{id}/rotate-secret":                                      {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/admin/oidc":                                                                   {class: classSession},
	"DELETE /api/v1/admin/oidc/links":                                                          {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/saml/links":                                                          {class: classSession, stepUp: stepUpAlways},
	"PUT /api/v1/admin/oidc":                                                                   {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/admin/plugins":                                                                {class: classMachine, keyScopes: []string{"plugins:read"}},
	"POST /api/v1/admin/plugins":                                                               {class: classSession},
	"DELETE /api/v1/admin/plugins/{id}":                                                        {class: classMachine, keyScopes: []string{"plugins:write"}},
	"PATCH /api/v1/admin/plugins/{id}":                                                         {class: classMachine, keyScopes: []string{"plugins:write"}},
	"GET /api/v1/admin/post-upgrade":                                                           {class: classMachine, keyScopes: []string{"settings:read"}},
	"GET /api/v1/admin/saml":                                                                   {class: classSession},
	"PUT /api/v1/admin/saml":                                                                   {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/admin/scopes":                                                                 {class: classMachine, keyScopes: []string{"credentials:read"}},
	"GET /api/v1/admin/security-warnings":                                                      {class: classMachine, keyScopes: []string{"settings:read"}},
	"GET /api/v1/admin/settings":                                                               {class: classMachine, keyScopes: []string{"settings:read"}},
	"PATCH /api/v1/admin/settings":                                                             {class: classSession, stepUp: stepUpConditional},
	"DELETE /api/v1/admin/settings/icon":                                                       {class: classSession},
	"GET /api/v1/admin/settings/icon":                                                          {class: classMachine, keyScopes: []string{"settings:read"}},
	"PATCH /api/v1/admin/settings/icon":                                                        {class: classSession},
	"POST /api/v1/admin/settings/icon":                                                         {class: classSession},
	"DELETE /api/v1/admin/settings/logo":                                                       {class: classSession},
	"POST /api/v1/admin/settings/logo":                                                         {class: classSession},
	"GET /api/v1/admin/settings/policy":                                                        {class: classMachine, keyScopes: []string{"settings:read"}},
	"GET /api/v1/admin/sla/policies":                                                           {class: classMachine, keyScopes: []string{"sla:read"}},
	"POST /api/v1/admin/sla/policies":                                                          {class: classMachine, keyScopes: []string{"sla:write"}},
	"DELETE /api/v1/admin/sla/policies/{id}":                                                   {class: classMachine, keyScopes: []string{"sla:write"}},
	"PATCH /api/v1/admin/sla/policies/{id}":                                                    {class: classMachine, keyScopes: []string{"sla:write"}},
	"GET /api/v1/admin/statuses":                                                               {class: classMachine, keyScopes: []string{"settings:read"}},
	"POST /api/v1/admin/statuses":                                                              {class: classSession},
	"DELETE /api/v1/admin/statuses/{id}":                                                       {class: classSession},
	"PATCH /api/v1/admin/statuses/{id}":                                                        {class: classSession},
	"GET /api/v1/admin/tags":                                                                   {class: classMachine, keyScopes: []string{"tags:read"}},
	"POST /api/v1/admin/tags":                                                                  {class: classMachine, keyScopes: []string{"tags:write"}},
	"DELETE /api/v1/admin/tags/{id}":                                                           {class: classMachine, keyScopes: []string{"tags:write"}},
	"POST /api/v1/admin/tags/{id}/restore":                                                     {class: classMachine, keyScopes: []string{"tags:write"}},
	"GET /api/v1/admin/users":                                                                  {class: classMachine, keyScopes: []string{"users:read"}},
	"POST /api/v1/admin/users":                                                                 {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/admin/users/import":                                                          {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/admin/users/import/preview":                                                  {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/users/{id}":                                                          {class: classSession},
	"GET /api/v1/admin/users/{id}":                                                             {class: classMachine, keyScopes: []string{"users:read"}},
	"PATCH /api/v1/admin/users/{id}":                                                           {class: classSession, stepUp: stepUpConditional},
	"DELETE /api/v1/admin/users/{id}/connections":                                              {class: classSession},
	"GET /api/v1/admin/users/{id}/connections":                                                 {class: classSession},
	"DELETE /api/v1/admin/users/{id}/connections/{grantId}":                                    {class: classSession},
	"GET /api/v1/admin/users/{id}/passkeys":                                                    {class: classSession},
	"DELETE /api/v1/admin/users/{id}/passkeys/{credId}":                                        {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/users/{id}/sso-binding":                                              {class: classSession, stepUp: stepUpAlways},
	"PUT /api/v1/admin/users/{id}/domain-exemption":                                            {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/admin/users/{id}/password":                                                   {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/admin/webhooks":                                                               {class: classMachine, keyScopes: []string{"webhooks:read"}},
	"GET /api/v1/admin/webhooks/message-fields":                                                {class: classMachine, keyScopes: []string{"webhooks:read"}},
	"POST /api/v1/admin/webhooks":                                                              {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/admin/webhooks/{id}":                                                       {class: classMachine, keyScopes: []string{"webhooks:write"}},
	"PATCH /api/v1/admin/webhooks/{id}":                                                        {class: classSession, stepUp: stepUpConditional},
	"GET /api/v1/admin/webhooks/{id}/deliveries":                                               {class: classMachine, keyScopes: []string{"webhooks:read"}},
	"POST /api/v1/admin/webhooks/{id}/deliveries/{delivery}/redeliver":                         {class: classMachine, keyScopes: []string{"tickets:read", "webhooks:write"}},
	"POST /api/v1/admin/webhooks/{id}/reapprove":                                               {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/auth/forgot-password":                                                        {class: classPublic},
	"POST /api/v1/auth/local/login":                                                            {class: classPublic},
	"POST /api/v1/auth/local/logout":                                                           {class: classPublic},
	"POST /api/v1/auth/local/mfa/verify":                                                       {class: classSession},
	"POST /api/v1/auth/local/passkey/finish":                                                   {class: classSession},
	"POST /api/v1/auth/local/passkey/start":                                                    {class: classSession},
	"POST /api/v1/auth/oauth/token":                                                            {class: classPublic},
	"GET /api/v1/auth/oidc/callback":                                                           {class: classPublic},
	"GET /api/v1/auth/oidc/login":                                                              {class: classPublic},
	"GET /api/v1/auth/providers":                                                               {class: classPublic},
	"POST /api/v1/auth/reset-password":                                                         {class: classPublic},
	"POST /api/v1/auth/saml/relink":                                                            {class: classSession},
	"POST /api/v1/auth/saml/slo":                                                               {class: classPublic},
	"POST /api/v1/auth/saml/acs":                                                               {class: classPublic},
	"GET /api/v1/auth/saml/complete":                                                           {class: classPublic},
	"GET /api/v1/auth/saml/login":                                                              {class: classPublic},
	"GET /api/v1/auth/saml/metadata":                                                           {class: classPublic},
	"POST /api/v1/auth/signup":                                                                 {class: classPublic},
	"GET /api/v1/auth/signup/status":                                                           {class: classPublic},
	"GET /api/v1/auth/verify-email":                                                            {class: classPublic},
	"POST /api/v1/auth/verify-email":                                                           {class: classPublic},
	"GET /api/v1/branding/icons/{file}":                                                        {class: classPublic},
	"GET /api/v1/branding/manifest.webmanifest":                                                {class: classPublic},
	"GET /api/v1/categories":                                                                   {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/categories/{id}/types":                                                        {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/categories/{id}/types/{typeId}/items":                                         {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/connect/approve":                                                             {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/connect/deny":                                                                {class: classPublic},
	"POST /api/v1/connect/request":                                                             {class: classPublic},
	"GET /api/v1/dashboard":                                                                    {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/groups":                                                                       {class: classMachine, keyScopes: []string{"groups:read"}, oauthScopes: []string{"groups:read"}},
	"DELETE /api/v1/guest/ccs/{ccId}":                                                          {class: classGuest},
	"GET /api/v1/guest/ccs":                                                                    {class: classGuest},
	"POST /api/v1/guest/ccs":                                                                   {class: classGuest},
	"POST /api/v1/guest/attachments":                                                           {class: classGuest},
	"GET /api/v1/guest/fields":                                                                 {class: classPublic},
	"POST /api/v1/guest/follow-up":                                                             {class: classGuest},
	"POST /api/v1/guest/replies":                                                               {class: classGuest},
	"POST /api/v1/guest/resend":                                                                {class: classPublic},
	"GET /api/v1/guest/ticket":                                                                 {class: classGuest},
	"POST /api/v1/guest/tickets":                                                               {class: classPublic},
	"GET /api/v1/logo":                                                                         {class: classPublic},
	"GET /api/v1/me":                                                                           {class: classMachine, oauthScopes: []string{}},
	"GET /api/v1/me/api-keys":                                                                  {class: classSession},
	"POST /api/v1/me/api-keys":                                                                 {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/me/api-keys/scopes":                                                           {class: classSession},
	"DELETE /api/v1/me/api-keys/{id}":                                                          {class: classSession},
	"PATCH /api/v1/me/appearance":                                                              {class: classSession},
	"DELETE /api/v1/me/connections":                                                            {class: classSession},
	"GET /api/v1/me/connections":                                                               {class: classSession},
	"DELETE /api/v1/me/connections/{id}":                                                       {class: classSession},
	"PATCH /api/v1/me/email-preferences":                                                       {class: classSession},
	"POST /api/v1/me/mfa/enroll":                                                               {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/me/mfa/enroll/confirm":                                                       {class: classSession, stepUp: stepUpAlways},
	"GET /api/v1/me/passkeys":                                                                  {class: classSession},
	"POST /api/v1/me/passkeys/register/finish":                                                 {class: classSession, stepUp: stepUpAlways},
	"POST /api/v1/me/passkeys/register/start":                                                  {class: classSession, stepUp: stepUpAlways},
	"DELETE /api/v1/me/passkeys/{id}":                                                          {class: classSession, stepUp: stepUpAlways},
	"PATCH /api/v1/me/password":                                                                {class: classSession},
	"POST /api/v1/me/reauth":                                                                   {class: classSession},
	"POST /api/v1/me/sessions/revoke":                                                          {class: classSession},
	"POST /api/v1/me/cc-link":                                                                  {class: classSession},
	"POST /api/v1/me/sessions/end-unverified":                                                  {class: classSession},
	"GET /api/v1/reports/kpi":                                                                  {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/setup":                                                                       {class: classPublic},
	"GET /api/v1/setup/status":                                                                 {class: classPublic},
	"GET /api/v1/site":                                                                         {class: classPublic},
	"GET /api/v1/staff":                                                                        {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/statuses":                                                                     {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/tags":                                                                         {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/tickets":                                                                      {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets":                                                                     {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/tickets/fields":                                                               {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/tickets/{id}":                                                                 {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"PATCH /api/v1/tickets/{id}":                                                               {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"DELETE /api/v1/tickets/{id}/ccs/{ccId}":                                                   {class: classSession},
	"GET /api/v1/tickets/{id}/ccs":                                                             {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/ccs":                                                            {class: classSession},
	"GET /api/v1/tickets/{id}/attachments":                                                     {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/attachments":                                                    {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/tickets/{id}/attachments/{attachId}":                                          {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/attachments/{attachId}/reputation":                              {class: classSession},
	"GET /api/v1/tickets/{id}/audit":                                                           {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/tickets/{id}/canned-responses":                                                {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/close":                                                          {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/tickets/{id}/custom-fields":                                                   {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"PUT /api/v1/tickets/{id}/custom-fields":                                                   {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"PUT /api/v1/tickets/{id}/requester":                                                       {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"DELETE /api/v1/tickets/{id}/follow":                                                       {class: classSession},
	"PUT /api/v1/tickets/{id}/follow":                                                          {class: classSession},
	"POST /api/v1/tickets/{id}/follow-up":                                                      {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/tickets/{id}/followers":                                                       {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"DELETE /api/v1/tickets/{id}/followers/{userId}":                                           {class: classSession},
	"PUT /api/v1/tickets/{id}/followers/{userId}":                                              {class: classSession},
	"GET /api/v1/tickets/{id}/history":                                                         {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"GET /api/v1/tickets/{id}/links":                                                           {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/links":                                                          {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}":                                  {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"POST /api/v1/tickets/{id}/reopen":                                                         {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/tickets/{id}/replies":                                                         {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/replies":                                                        {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"POST /api/v1/tickets/{id}/resolve":                                                        {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/tickets/{id}/tags":                                                            {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
	"POST /api/v1/tickets/{id}/tags":                                                           {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"DELETE /api/v1/tickets/{id}/tags/{tagId}":                                                 {class: classMachine, keyScopes: []string{"tickets:write"}, oauthScopes: []string{"tickets:write"}},
	"GET /api/v1/users/lookup":                                                                 {class: classSession},
	"GET /health":                                                                              {class: classPublic},
}

// measuredRule is the rule the router's own middleware gives a route.
func measuredRule(ra routeAuth) routeRule {
	var rule routeRule
	switch {
	case ra.guest:
		rule.class = classGuest
	case ra.public:
		rule.class = classPublic
	case ra.apiKey || ra.oauth:
		rule.class = classMachine
		rule.keyScopes = ra.keyScopes
		if ra.oauth {
			rule.oauthScopes = ra.oauthScopes
			if rule.oauthScopes == nil {
				rule.oauthScopes = []string{}
			}
		}
	default:
		rule.class = classSession
	}
	if ra.stepUp {
		rule.stepUp = stepUpAlways
	}
	return rule
}

// pasteRow is the line to add to routePolicy for a route the router serves and
// the table does not list, built from what the router measures. A builder who
// adds a route by decision pastes it in (keeping the map sorted and running
// gofmt) and reads it once. The router cannot see a conditional step-up, which
// the handler decides, so that mark is added by hand: the line says so.
func pasteRow(key string, rule routeRule) string {
	list := func(v []string) string {
		q := make([]string, len(v))
		for i, x := range v {
			q[i] = strconv.Quote(x)
		}
		return "[]string{" + strings.Join(q, ", ") + "}"
	}
	fields := []string{"class: " + map[routeClass]string{
		classPublic: "classPublic", classGuest: "classGuest", classSession: "classSession", classMachine: "classMachine",
	}[rule.class]}
	if len(rule.keyScopes) > 0 {
		fields = append(fields, "keyScopes: "+list(rule.keyScopes))
	}
	if rule.oauthScopes != nil {
		fields = append(fields, "oauthScopes: "+list(rule.oauthScopes))
	}
	if rule.stepUp == stepUpAlways {
		fields = append(fields, "stepUp: stepUpAlways")
	}
	return strconv.Quote(key) + ": {" + strings.Join(fields, ", ") + "},"
}

func scopesString(s []string, refused bool) string {
	if refused {
		return "refused"
	}
	return "[" + strings.Join(s, ",") + "]"
}

// Every route has a row and every row a route; the class, the scopes and the
// "always" step-up mark are the ones the router measures. The name is H3-H5's
// (its capability table reads this map); it checks every route, not only the
// machine ones.
func TestRoutePolicy_EveryMachineRouteIsListed(t *testing.T) {
	keys := map[string]probeKey{}
	routes := walkRouter(t, routeOnlyServer(keys))

	var problems []string
	for key, r := range routes {
		want, listed := routePolicy[key]
		ra := probeRoute(t, r, keys)
		got := measuredRule(ra)
		if !listed {
			problems = append(problems, key+" is served but has no row in routePolicy. As the router measures it, paste:\n\t"+
				pasteRow(key, got)+"\n\t(a handler that asks for a fresh proof for some bodies needs stepUp: stepUpConditional added by hand)")
			continue
		}
		bad := func(format string, args ...any) {
			problems = append(problems, key+": "+fmt.Sprintf(format, args...))
		}
		if got.class != want.class {
			bad("the router measures class %s; the row says %s", got.class, want.class)
			continue
		}
		if want.class == classMachine {
			if !slices.Equal(got.keyScopes, want.keyScopes) {
				bad("an API key needs %v; the row says %v", got.keyScopes, want.keyScopes)
			}
			if (got.oauthScopes == nil) != (want.oauthScopes == nil) || !slices.Equal(got.oauthScopes, want.oauthScopes) {
				bad("an OAuth client needs %s; the row says %s",
					scopesString(got.oauthScopes, got.oauthScopes == nil), scopesString(want.oauthScopes, want.oauthScopes == nil))
			}
			// A machine route that asks for no scope hands every credential
			// in: GET /me, the one exception (it says who the caller is).
			if len(want.keyScopes) == 0 && key != "GET /api/v1/me" {
				bad("a machine route admits a credential with no scope")
			}
			if len(want.oauthScopes) == 0 && want.oauthScopes != nil && key != "GET /api/v1/me" {
				bad("a machine route admits an OAuth client with no scope")
			}
		}
		switch want.stepUp {
		case stepUpAlways:
			if !ra.stepUp {
				bad("the row says step-up always; a stale session is not refused")
			} else if ra.stepUpAnswer != "403 reauth_required" {
				bad("a stale session is answered %q, not 403 reauth_required", ra.stepUpAnswer)
			}
		default:
			if ra.stepUp {
				bad("a stale session is refused by the router, so the row must say always; it says %s", want.stepUp)
			}
		}
	}
	for key := range routePolicy {
		if _, ok := routes[key]; !ok {
			problems = append(problems, key+" has a row in routePolicy but the router does not serve it")
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

// Every credential-using operation the table calls machine names the scopes it
// needs and no route outside the table asks for a scope that does not exist.
func TestRoutePolicy_NamesRealScopes(t *testing.T) {
	known := map[string]bool{}
	for _, sc := range auth.All() {
		known[sc.String()] = true
	}
	for key, rule := range routePolicy {
		for _, sc := range append(slices.Clone(rule.keyScopes), rule.oauthScopes...) {
			if !known[sc] {
				t.Errorf("%s: %q is not a scope", key, sc)
			}
		}
	}
}

// What stays pinned by count, and what does not. The step-up counts are
// pinned: stepUpConditional is the one mark the router cannot measure (the
// handler decides, and three handler tests hold it), so a row that gains or
// loses it silently would pass every other check. The class totals are not:
// every row's class is measured against the router by
// TestRoutePolicy_EveryMachineRouteIsListed, in both directions, so a route
// that moved class fails there with its name; a total on top of that only made
// every route added by decision edit four numbers as well as one row.
//
// Update the two numbers below, and DESIGN's fresh-proof section, when a route
// that asks is added by decision.
func TestRoutePolicy_StepUpCounts(t *testing.T) {
	steps := map[stepUp]int{}
	for _, rule := range routePolicy {
		steps[rule.stepUp]++
	}
	// DESIGN, Fresh proof: twenty-eight routes always ask, three ask for some bodies
	// (seventeen, and three more: approving a connection, clearing an account's
	// SSO binding, and an account's exemption from the allowed-domain list, and two
	// more: clearing the links to an earlier identity provider, and the two CSV
	// import routes). The twenty-eight include the four writes of the outgoing-mail server and its switch (#872).
	if steps[stepUpAlways] != 28 || steps[stepUpConditional] != 3 {
		t.Errorf("step-up rows: %d always, %d conditional; want 28 and 3. Update these numbers (and DESIGN) when a route that asks is added by decision", steps[stepUpAlways], steps[stepUpConditional])
	}
}

func TestPasteRow(t *testing.T) {
	for _, tc := range []struct {
		key  string
		rule routeRule
		want string
	}{
		{"GET /api/v1/x", routeRule{class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},
			`"GET /api/v1/x": {class: classMachine, keyScopes: []string{"tickets:read"}, oauthScopes: []string{"tickets:read"}},`},
		{"POST /api/v1/y", routeRule{class: classMachine, keyScopes: []string{"a:read", "b:write"}, oauthScopes: nil},
			`"POST /api/v1/y": {class: classMachine, keyScopes: []string{"a:read", "b:write"}},`},
		{"GET /api/v1/me", routeRule{class: classMachine, oauthScopes: []string{}},
			`"GET /api/v1/me": {class: classMachine, oauthScopes: []string{}},`},
		{"POST /api/v1/z", routeRule{class: classSession, stepUp: stepUpAlways},
			`"POST /api/v1/z": {class: classSession, stepUp: stepUpAlways},`},
		{"GET /api/v1/p", routeRule{class: classPublic}, `"GET /api/v1/p": {class: classPublic},`},
		{"GET /api/v1/g", routeRule{class: classGuest}, `"GET /api/v1/g": {class: classGuest},`},
	} {
		if got := pasteRow(tc.key, tc.rule); got != tc.want {
			t.Errorf("pasteRow(%s):\n got %s\nwant %s", tc.key, got, tc.want)
		}
	}
}
