import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listAdminAudit, listUsersPage, type AdminAuditFilters } from '@/api/admin'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { AuditDiff } from '@/components/AuditDiff'
import { CustomFieldAuditContext } from '@/components/admin/CustomFieldAuditContext'
import { CredentialAuditContext } from '@/components/admin/CredentialAuditContext'
import { CatalogueAuditContext } from '@/components/admin/CatalogueAuditContext'
import { AuditProvenance } from '@/components/AuditProvenance'
import { DOOR_LABELS } from '@/lib/auditDoors'
import { parseAuditSearch } from '@/lib/auditSearch'
import { followEntryLabel, isFollowAction } from '@/lib/followAudit'
import { isReplyAction, replyActionLabel } from '@/lib/replyAudit'
import { connectionAuditLine, isConnectionEntity } from '@/lib/connectionAudit'
import { CUSTOM_FIELD_CHANGED, changedFieldName } from '@/lib/customFieldAudit'
import { EyeOffIcon } from 'lucide-react'
import { AUDIT_VIAS } from '@/api/types'
import type { AdminAuditEntry, AdminAuditProvenanceFilters, AuditVia } from '@/api/types'

const PAGE_SIZE = 50

// audit.DetailsSearchMaxDays on the server: the longest date range inside which a
// search looks in the change details. The response says why it did not, not how
// long the limit is, so a change to the server's value must be made here too.
const DETAILS_SEARCH_MAX_DAYS = 90

// The 400 codes the server answers a bad date range with, on a text search.
const DATE_RANGE_REFUSALS = ['date_range_too_long', 'invalid_date_range']

// Known entity types an audit entry can name today (audit.Entry.EntityType's
// own comment: "ticket", "user", "group", etc.) — a starting set, not an
// enum the server enforces. The filter still accepts any string typed
// directly; this is only what the dropdown offers.
const ENTITY_TYPES = ['ticket', 'user', 'user_import', 'group', 'sla_policy', 'category', 'type', 'item', 'custom_field', 'oauth_client', 'webhook', 'oauth_grant', 'oauth_connections']

// Actions whose label is not the action's name spelled out. user_created is
// the account a person was given (#878), on the user entity.
const ACTION_LABELS: Record<string, string> = { user_created: 'Account created' }

function labelFor(action: string): string {
  return ACTION_LABELS[action] ?? action.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase())
}

// Local-datetime-input value ("2026-01-01T12:00") to the RFC3339 the API
// filter wants, in this browser's own offset — an admin picking "today at
// 9am" means their 9am, not UTC's.
function toRFC3339(local: string): string | undefined {
  if (!local) return undefined
  const d = new Date(local)
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString()
}

interface FilterState {
  entityType: string
  action: string
  actorId: string
  // The name of the chosen actor, so the filter can say who it is set to without
  // another request.
  actorName: string
  from: string
  to: string
  q: string
  hideReplies: boolean
  // The door ('' for any) and the credential (an API key's or an OAuth client's
  // row id, '' for any). The credential is set by the link on the API Keys and
  // OAuth Clients pages, never typed.
  via: AuditVia | ''
  credentialId: string
}

const EMPTY_FILTERS: FilterState = {
  entityType: '', action: '', actorId: '', actorName: '', from: '', to: '', q: '', hideReplies: false,
  via: '', credentialId: '',
}

// "What this credential did" on the API Keys and OAuth Clients pages links here
// with ?credential_id= (the route's validateSearch reads it the same way). Read
// once, when the page opens; anything that is not a UUID is ignored rather than
// sent to be refused.
function credentialFromAddress(): string {
  return parseAuditSearch(Object.fromEntries(new URLSearchParams(window.location.search))).credential_id ?? ''
}

// Clearing the filter takes ?credential_id= out of the address too, or a reload,
// or Back, would apply it again. replaceState and not a navigation: the page is
// the same page, and the router has nothing to do.
function forgetCredentialInAddress() {
  const { pathname, search, hash } = window.location
  const params = new URLSearchParams(search)
  if (!params.has('credential_id')) return
  params.delete('credential_id')
  const rest = params.toString()
  window.history.replaceState(window.history.state, '', `${pathname}${rest ? `?${rest}` : ''}${hash}`)
}

// The fewest characters worth a search: a single letter names half the instance.
const ACTOR_MIN_QUERY = 2
const ACTOR_HITS = 10

// The Actor filter. An entry's actor can be anybody, a requester who replied or a
// service account as much as a colleague, so the choices come from the account
// search (GET /admin/users, administrators only, as this page is) and not from
// the staff list, which names staff and whoever holds a ticket and no other
// requester. A search rather than a pick list because the accounts are not a
// short list: type, then choose.
function ActorFilter({
  actorId, actorName, onChange,
}: {
  actorId: string
  actorName: string
  onChange: (id: string, name: string) => void
}) {
  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(search.trim()), 300)
    return () => clearTimeout(timer)
  }, [search])

  const searching = !actorId && debounced.length >= ACTOR_MIN_QUERY
  const { data: hits = [], isFetching } = useQuery({
    queryKey: ['adminAuditActors', debounced],
    queryFn: async () => (await listUsersPage(1, { q: debounced, perPage: ACTOR_HITS })).users,
    enabled: searching,
  })

  if (actorId) {
    return (
      <div className="space-y-1">
        <Label>Actor</Label>
        <div className="flex items-center gap-2 text-sm">
          <span className="font-medium text-fg wrap-anywhere">{actorName || actorId}</span>
          <Button
            type="button" variant="ghost" size="sm"
            aria-label="Clear actor"
            onClick={() => { setSearch(''); setDebounced(''); onChange('', '') }}
          >
            Clear
          </Button>
        </div>
      </div>
    )
  }
  return (
    <div className="relative space-y-1">
      <Label htmlFor="audit-actor">Actor</Label>
      <Input
        id="audit-actor"
        value={search}
        onChange={(e) => setSearch(e.target.value)}
        placeholder="Anyone (type a name or email)"
        autoComplete="off"
      />
      {searching && (
        <ul className="absolute z-10 mt-1 max-h-56 w-full overflow-auto rounded-md border bg-card shadow-md">
          {hits.map((u) => (
            <li key={u.id}>
              <button
                type="button"
                className="block w-full px-3 py-2 text-left text-sm hover:bg-muted"
                onClick={() => { setSearch(''); setDebounced(''); onChange(u.id, u.display_name) }}
              >
                <span className="font-medium text-fg">{u.display_name}</span>{' '}
                <span className="text-fg-faint wrap-anywhere">{u.email}</span>
              </button>
            </li>
          ))}
          {hits.length === 0 && (
            <li className="px-3 py-2 text-sm text-fg-faint">{isFetching ? 'Searching…' : 'Nobody matches.'}</li>
          )}
        </ul>
      )}
    </div>
  )
}

// #129's admin-wide half: searchable across every entity, not just one
// ticket — see handleListAdminAudit. Administrators only: the route, the nav
// entry and the API all refuse everyone else.
export function AdminAuditPage() {
  const [filters, setFilters] = useState<FilterState>(() => ({ ...EMPTY_FILTERS, credentialId: credentialFromAddress() }))
  const [offset, setOffset] = useState(0)

  const apiFilters: AdminAuditFilters & AdminAuditProvenanceFilters = {
    entity_type: filters.entityType || undefined,
    action: filters.action.trim() || undefined,
    actor_id: filters.actorId || undefined,
    from: toRFC3339(filters.from),
    to: toRFC3339(filters.to),
    q: filters.q.trim() || undefined,
    exclude_action: filters.hideReplies ? ['reply_added', 'note_added'] : undefined,
    via: filters.via || undefined,
    credential_id: filters.credentialId || undefined,
    limit: PAGE_SIZE,
    offset,
  }

  const { data, isLoading, isError, error } = useQuery({
    queryKey: ['adminAudit', apiFilters],
    queryFn: () => listAdminAudit(apiFilters),
  })

  function updateFilter<K extends keyof FilterState>(key: K, value: FilterState[K]) {
    setFilters((f) => ({ ...f, [key]: value }))
    setOffset(0)
  }

  // A text search over a range longer than the limit, or with From after To, is a
  // 400 with its own code. It is the person's input to fix, so it is shown by the
  // fields that caused it and not as a failure to load.
  const rangeRefusal =
    isError && DATE_RANGE_REFUSALS.includes(extractErrorCode(error)) ? extractError(error) : ''

  const entries = data?.entries ?? []
  const total = data?.total ?? 0
  // The server stops counting at a cap and says so; a capped total is a floor,
  // so it reads "10,000+". An uncapped one is exact, even when it equals the cap.
  const fmt = (n: number) => n.toLocaleString('en-US')
  const totalLabel = `${fmt(total)}${data?.total_capped ? '+' : ''}`
  // The server says whether another page exists; the total is for display.
  const hasNextPage = data?.has_more ?? false

  return (
    <Layout>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold text-fg">Audit Log</h1>
          <p className="mt-1 text-sm text-fg-faint">
            Every recorded change, across tickets, accounts and settings.
          </p>
        </div>

        <div className="grid grid-cols-2 gap-4 rounded-lg border bg-card p-4 md:grid-cols-3 lg:grid-cols-6">
          <div className="space-y-1">
            <Label htmlFor="audit-entity-type">Entity type</Label>
            <Select
              id="audit-entity-type"
              value={filters.entityType}
              onChange={(e) => updateFilter('entityType', e.target.value)}
            >
              <option value="">All</option>
              {ENTITY_TYPES.map((t) => (
                <option key={t} value={t}>{t}</option>
              ))}
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="audit-action">Action</Label>
            <Input
              id="audit-action"
              value={filters.action}
              onChange={(e) => updateFilter('action', e.target.value)}
              placeholder="resolved"
            />
          </div>
          <ActorFilter
            actorId={filters.actorId}
            actorName={filters.actorName}
            onChange={(id, name) => {
              setFilters((f) => ({ ...f, actorId: id, actorName: name }))
              setOffset(0)
            }}
          />
          <div className="space-y-1">
            <Label htmlFor="audit-from">From</Label>
            <Input
              id="audit-from" type="datetime-local"
              value={filters.from}
              onChange={(e) => updateFilter('from', e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="audit-to">To</Label>
            <Input
              id="audit-to" type="datetime-local"
              value={filters.to}
              onChange={(e) => updateFilter('to', e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="audit-via">Door</Label>
            <Select
              id="audit-via"
              value={filters.via}
              onChange={(e) => updateFilter('via', e.target.value as AuditVia | '')}
            >
              <option value="">Any</option>
              {AUDIT_VIAS.map((v) => (
                <option key={v} value={v}>{DOOR_LABELS[v]}</option>
              ))}
            </Select>
          </div>
          {filters.credentialId && (
            <div className="space-y-1">
              <span id="audit-credential" className="text-sm font-medium leading-none text-fg">Credential</span>
              <div className="flex items-center gap-2 text-sm" role="group" aria-labelledby="audit-credential">
                <span className="font-mono text-xs text-fg wrap-anywhere">{filters.credentialId}</span>
                <Button
                  type="button" variant="ghost" size="sm"
                  aria-label="Clear credential"
                  onClick={() => { updateFilter('credentialId', ''); forgetCredentialInAddress() }}
                >
                  Clear
                </Button>
              </div>
            </div>
          )}
          <div className="space-y-1">
            <Label htmlFor="audit-q">Search</Label>
            <Input
              id="audit-q"
              value={filters.q}
              onChange={(e) => updateFilter('q', e.target.value)}
              placeholder="entity, action, person or change"
            />
          </div>
          {rangeRefusal && (
            <p role="alert" className="col-span-full text-sm text-danger-fg">{rangeRefusal}</p>
          )}
          <div className="flex items-center gap-2 col-span-full">
            <input
              id="audit-hide-replies"
              type="checkbox"
              checked={filters.hideReplies}
              onChange={(e) => updateFilter('hideReplies', e.target.checked)}
            />
            <Label htmlFor="audit-hide-replies">Hide replies and notes</Label>
          </div>
        </div>

        {filters.q.trim() && data?.details_skipped_reason && (
          // The date pickers it points at are the From and To above.
          <p className="-mt-3 text-sm text-fg-faint">
            Pick a date range of up to {DETAILS_SEARCH_MAX_DAYS} days to also search inside change details
          </p>
        )}

        {isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : rangeRefusal && !data ? null : isError && !data ? (
          // Nothing to show. That includes a changed filter or page: each is its own
          // query key with no placeholderData, so it never inherits the last results.
          // A failed refresh with results already loaded is the notice below.
          <p role="alert" className="text-sm text-danger-fg">Could not load the audit log.</p>
        ) : (
          <>
            {isError && (
              <p role="alert" className="text-sm text-danger-fg">Couldn't refresh the results. Showing what was loaded before.</p>
            )}
            <div className="rounded-lg border bg-card overflow-x-auto">
              <table className="w-full text-sm">
                <thead className="bg-subtle text-xs text-fg-faint uppercase">
                  <tr>
                    <th className="px-4 py-3 text-left">When</th>
                    <th className="px-4 py-3 text-left">Entity</th>
                    <th className="px-4 py-3 text-left">Action</th>
                    <th className="px-4 py-3 text-left">Actor</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {entries.map((e: AdminAuditEntry) => (
                    <tr key={e.id} className="align-top">
                      <td className="whitespace-nowrap px-4 py-3 text-fg-faint">
                        {new Date(e.created_at).toLocaleString()}
                      </td>
                      <td className="px-4 py-3 text-fg-muted">
                        <span className="font-mono text-xs">{e.entity_type}</span>
                      </td>
                      <td className="px-4 py-3">
                        <span className="font-medium text-fg">{isReplyAction(e.action) ? replyActionLabel(e.action) : (followEntryLabel(e) ?? labelFor(e.action))}</span>
                        {e.entity_type === 'custom_field' && <CustomFieldAuditContext before={e.before} after={e.after} />}
                        <CatalogueAuditContext entityType={e.entity_type} before={e.before} after={e.after} />
                        {e.action === CUSTOM_FIELD_CHANGED && <ChangedFieldName before={e.before} after={e.after} />}
                        {(e.entity_type === 'oauth_client' || e.entity_type === 'webhook') && (
                          <CredentialAuditContext entityType={e.entity_type} before={e.before} after={e.after} />
                        )}
                        {isConnectionEntity(e.entity_type, e.action) && (
                          <p className="mt-0.5 text-fg-muted wrap-anywhere">{connectionAuditLine(e.entity_type, e.action, e.before, e.after)}</p>
                        )}
                        {/* A follow entry's diff only repeats what its label says. */}
                        {!isFollowAction(e.action) && !isReplyAction(e.action) && <AuditDiff before={e.before} after={e.after} names={e.names} />}
                        {e.entity_type === 'email_template' && e.before && !e.after && <RemovedTemplateText before={e.before} />}
                      </td>
                      <td className="px-4 py-3 text-fg-muted wrap-anywhere">
                        {e.actor_masked
                          ? <span className="italic text-fg-faint"><EyeOffIcon aria-hidden="true" className="mr-1 inline h-3.5 w-3.5" />Requester (name hidden)</span>
                          : (e.actor_name || (isReplyAction(e.action) ? (e.actor_id ? 'Someone' : 'A guest') : '—'))}
                        {' '}
                        <AuditProvenance via={e.via} credentialKind={e.credential_kind} credentialId={e.credential_id} />
                      </td>
                    </tr>
                  ))}
                  {entries.length === 0 && (
                    <tr>
                      <td colSpan={4} className="px-4 py-8 text-center text-fg-faint">
                        Nothing matches these filters.
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>

            <div className="flex items-center justify-between">
              <p className="text-sm text-fg-faint">
                {entries.length === 0
                  ? ''
                  : `${fmt(offset + 1)}–${fmt(offset + entries.length)} of ${totalLabel}`}
              </p>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  disabled={offset === 0}
                  onClick={() => setOffset((o) => Math.max(0, o - PAGE_SIZE))}
                >
                  Previous
                </Button>
                <Button
                  variant="outline"
                  disabled={!hasNextPage}
                  onClick={() => setOffset((o) => o + PAGE_SIZE)}
                >
                  Next
                </Button>
              </div>
            </div>
          </>
        )}
      </div>
    </Layout>
  )
}

// A replaced custom field value writes an entry whose two sides are the same,
// so the diff shows nothing: this says which field it was.
function ChangedFieldName({ before, after }: Pick<AdminAuditEntry, 'before' | 'after'>) {
  const name = changedFieldName({ before, after })
  return name ? <p className="mt-1 text-fg-faint wrap-anywhere">Changed <span className="font-medium">{name}</span></p> : null
}

// #158: reverting an email template deletes the edited text, and the revert
// dialog promises it stays in the audit log. A revert has no "after", which
// AuditDiff leaves out on purpose for every other entity type, so this entity
// type alone shows what was removed.
function RemovedTemplateText({ before }: { before: Record<string, unknown> }) {
  const subject = typeof before.template_subject === 'string' ? before.template_subject : ''
  const body = typeof before.template_body === 'string' ? before.template_body : ''
  const html = typeof before.template_html === 'string' ? before.template_html : ''
  return (
    <div className="mt-1 border-l-2 border-border pl-2 text-fg-faint">
      <p>Removed text:</p>
      {subject && <p className="wrap-anywhere"><span className="font-mono">template_subject</span>: {subject}</p>}
      <pre className="whitespace-pre-wrap font-mono text-xs [overflow-wrap:anywhere]">{body}</pre>
      {/* Source text, never markup: it is shown, not rendered. */}
      {html && (
        <>
          <p className="mt-1">Removed HTML part:</p>
          <pre className="whitespace-pre-wrap font-mono text-xs [overflow-wrap:anywhere]">{html}</pre>
        </>
      )}
    </div>
  )
}
