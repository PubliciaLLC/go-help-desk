import { Fragment, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listWebhooks, createWebhook, updateWebhook, deleteWebhook, reapproveWebhook, listWebhookDeliveries, redeliverWebhook, listCategories, listGroups } from '@/api/admin'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Spinner } from '@/components/ui/spinner'
import { PlusIcon, PencilIcon, Trash2Icon } from 'lucide-react'
import type { WebhookConfig, WebhookDelivery, WebhookDeliveryRecord, WebhookFilter, Category, Group } from '@/api/types'
import { useCreateDisclosure } from '@/components/admin/useCreateDisclosure'
import { CreateStatus } from '@/components/admin/CreateStatus'
import { isOptIn, FORMATS, isChatFormat, type FormState, emptyForm, fromHook, NO_FILTER, apiHasConditions, canSubmit, toInput } from '@/pages/admin/webhookForm'
import { WebhookFields } from '@/pages/admin/WebhookFields'

const formatLabel = (f: string) => FORMATS.find((x) => x.value === f)?.label ?? f

const FAILURE_LABEL: Record<string, string> = {
  timeout: 'timed out', dns: 'host not found', tls: 'TLS error',
  blocked_address: 'blocked address', connection: 'connection failed', other: 'error',
}

function LastDelivery({ d }: { d: WebhookDelivery | null | undefined }) {
  if (d == null) return <span className="text-xs text-fg-faint">No deliveries yet</span>
  const ok = d.error === ''
  const what = ok || d.error === 'http_status' ? String(d.status) : (FAILURE_LABEL[d.error] ?? 'error')
  return (
    <div className="space-y-0.5">
      <span className={ok
        ? 'rounded bg-success-soft px-1.5 py-0.5 text-xs text-success-fg-strong'
        : 'rounded bg-danger-soft px-1.5 py-0.5 text-xs text-danger-fg-strong'}>
        {ok ? 'Delivered' : 'Failing'} · {what}
      </span>
      <time dateTime={d.at} className="block text-xs text-fg-faint">
        {new Date(d.at).toLocaleString()}
      </time>
    </div>
  )
}

// The chips the list shows for a hook's filter: "All tickets" for none,
// otherwise "All except" when inverted, then one chip per kind of condition,
// its values joined by "or". An id that names nothing reads as deleted.
function filterSummary(
  f: WebhookFilter | undefined,
  categories: Category[] | undefined,
  groups: Group[] | undefined,
): string[] {
  const filter = f ?? NO_FILTER
  if (!apiHasConditions(filter)) return ['All tickets']
  const chips: string[] = []
  if (filter.invert) chips.push('All except')
  if (filter.category_ids.length > 0) {
    chips.push(`Category: ${filter.category_ids.map((id) => nameOf(categories, id, 'Deleted category')).join(' or ')}`)
  }
  // Counts, not names: naming them would take a request per category and type
  // for every row.
  if (filter.type_ids?.length) chips.push(`Type: ${filter.type_ids.length} selected`)
  if (filter.item_ids?.length) chips.push(`Item: ${filter.item_ids.length} selected`)
  if (filter.priorities.length > 0) chips.push(`Priority: ${filter.priorities.join(' or ')}`)
  if (filter.group_ids.length > 0) {
    chips.push(`Group: ${filter.group_ids.map((id) => nameOf(groups, id, 'Deleted group')).join(' or ')}`)
  }
  return chips
}

// nameOf is the name of the category or group with id. While the list is still
// loading it shows a placeholder, not "deleted".
function nameOf(list: { id: string; name: string }[] | undefined, id: string, gone: string): string {
  if (list === undefined) return '…'
  return list.find((x) => x.id === id)?.name ?? gone
}

// How many events have a custom message layout (#697).
const customCount = (h: WebhookConfig) => Object.keys(h.message_layouts ?? {}).length

// The one refusal an operator is likely to hit: a hook pointed at something on
// their own network. Said plainly rather than as a generic failure.
function describe(err: unknown): string {
  const message = extractError(err)
  if (extractErrorCode(err) === 'invalid_url') {
    return `The URL was refused: ${message}. Webhook targets must be public http or https addresses; private, loopback and link-local addresses are blocked.`
  }
  if (extractErrorCode(err) === 'webhook_secret_unreadable') {
    return 'Its signing secret cannot be read. Choose Edit and enter a new one first.'
  }
  return message
}

// ── Edit row ──────────────────────────────────────────────────────────────────

function EditRow({
  hook,
  onClose,
  categories,
  groups,
}: {
  hook: WebhookConfig
  onClose: () => void
  categories: Category[] | undefined
  groups: Group[] | undefined
}) {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(() => fromHook(hook))
  const [error, setError] = useState('')

  const save = useMutation({
    mutationFn: () => updateWebhook(hook.id, toInput(form)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['admin', 'webhooks'] })
      onClose()
    },
    onError: (err) => setError(describe(err)),
  })

  return (
    <tr>
      <td colSpan={6} className="bg-subtle px-4 py-4">
        <form
          aria-label="Edit webhook"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (canSubmit(form)) save.mutate()
          }}
        >
          <WebhookFields
            form={form}
            onChange={(f) => {
              setForm(f)
              setError('')
            }}
            secretHint="At least 16 characters. Leave empty to keep the current secret. Typing here replaces it."
            categories={categories}
            groups={groups}
          />
          {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
          <div className="flex gap-2">
            <Button type="submit" size="sm" disabled={!canSubmit(form) || save.isPending}>
              {save.isPending ? 'Saving…' : 'Save'}
            </Button>
            <Button type="button" size="sm" variant="outline" onClick={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      </td>
    </tr>
  )
}

// ── Delivery history ──────────────────────────────────────────────────────────

const DROP_LABEL: Record<string, string> = {
  disabled: 'hook switched off', unsubscribed: 'no longer subscribed to the event',
  url_changed: 'URL changed', filter: 'filter no longer admits the ticket',
  paused: "its API key, or that key's owner, is no longer active", unbuildable: 'body could not be built',
}

// What a delivery's outcome is called: "ok" or a failure class, nothing more.
// The server keeps no error text (#448).
function outcome(d: WebhookDeliveryRecord): string {
  if (d.result === 'ok') return `Delivered · ${d.status}`
  if (d.result === 'dropped') return `Dropped · ${DROP_LABEL[d.drop_reason ?? ''] ?? 'no longer wanted'}`
  const what = d.result === 'http_status' ? String(d.status) : (FAILURE_LABEL[d.result] ?? 'error')
  return d.retrying ? `Retrying · ${what}` : `Failed · ${what}`
}

function HistoryRow({ hook }: { hook: WebhookConfig }) {
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const query = useQuery({
    queryKey: ['admin', 'webhooks', hook.id, 'deliveries'],
    queryFn: () => listWebhookDeliveries(hook.id),
  })
  const { data: deliveries, isLoading } = query

  const redeliver = useMutation({
    mutationFn: (deliveryId: string) => redeliverWebhook(hook.id, deliveryId),
    onSuccess: () => {
      setError('')
      setNotice('Queued for redelivery. It appears here once it has been sent.')
    },
    onError: (err) => {
      setNotice('')
      setError(describe(err))
    },
  })

  return (
    <tr>
      <td colSpan={6} className="bg-subtle px-4 py-4">
        <section aria-label="Delivery history" className="space-y-2">
          <p className="text-xs text-fg-faint">
            The last 25 deliveries. Outcomes only: no payloads and no error text are kept.
            Redeliver sends the event again as a new delivery; a chat message is rebuilt from the ticket as it is now.
          </p>
          {notice && <p role="status" className="text-sm text-success-fg">{notice}</p>}
          {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
          <QueryError query={query} what="deliveries" />
          {isLoading ? (
            <Spinner />
          ) : query.isError && deliveries === undefined ? null : (deliveries ?? []).length === 0 ? (
            <p className="text-sm text-fg-faint">No deliveries yet.</p>
          ) : (
            <table className="w-full text-xs">
              <thead className="text-left uppercase text-fg-faint">
                <tr>
                  <th className="py-1 pr-3">Event</th>
                  <th className="py-1 pr-3">Result</th>
                  <th className="py-1 pr-3">Attempts</th>
                  <th className="py-1 pr-3">Last attempt</th>
                  <th className="py-1 text-right"><span className="sr-only">Actions</span></th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {(deliveries ?? []).map((d) => (
                  <tr key={d.id}>
                    <td className="py-1 pr-3 font-mono">{d.event}</td>
                    <td className="py-1 pr-3">{outcome(d)}</td>
                    <td className="py-1 pr-3">{d.attempts}</td>
                    <td className="py-1 pr-3">
                      <time dateTime={d.last_attempt_at}>{new Date(d.last_attempt_at).toLocaleString()}</time>
                    </td>
                    <td className="py-1 text-right">
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={redeliver.isPending}
                        onClick={() => redeliver.mutate(d.id)}
                      >
                        Redeliver
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      </td>
    </tr>
  )
}

// ── Page ──────────────────────────────────────────────────────────────────────

export function WebhooksPage() {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(emptyForm)
  const [createEnabled, setCreateEnabled] = useState(true)
  const [createError, setCreateError] = useState('')
  const [rowError, setRowError] = useState('')
  const [editingId, setEditingId] = useState<string | null>(null)
  const [historyId, setHistoryId] = useState<string | null>(null)
  const [pendingDelete, setPendingDelete] = useState<WebhookConfig | null>(null)
  const query = useQuery({
    queryKey: ['admin', 'webhooks'],
    queryFn: listWebhooks,
  })
  const { data: hooks = [], isLoading } = query
  const { data: categories } = useQuery({ queryKey: ['admin', 'categories'], queryFn: listCategories })
  const { data: groups } = useQuery({ queryKey: ['admin', 'groups'], queryFn: listGroups })

  const refresh = () => qc.invalidateQueries({ queryKey: ['admin', 'webhooks'] })

  const createMutation = useMutation({
    mutationFn: () => createWebhook({ ...toInput(form), url: form.url.trim(), ...(createEnabled ? {} : { enabled: false }) }),
    onSuccess: () => {
      // The form closes and resets. The secret is not left sitting in a field
      // after it has been sent, and nothing typed is kept for the next hook.
      setForm(emptyForm)
      setCreateEnabled(true)
      setCreateError('')
      create.done('Webhook created')
      refresh()
    },
    onError: (err) => setCreateError(describe(err)),
  })

  const create = useCreateDisclosure({
    addLabel: 'Add new webhook',
    discard: () => {
      setForm(emptyForm)
      setCreateEnabled(true)
      setCreateError('')
    },
    isDirty: () => JSON.stringify(form) !== JSON.stringify(emptyForm) || !createEnabled,
    busy: createMutation.isPending,
  })

  const toggleMutation = useMutation({
    mutationFn: (h: WebhookConfig) => updateWebhook(h.id, { enabled: !h.enabled }),
    onSuccess: () => {
      setRowError('')
      refresh()
    },
    onError: (err) => setRowError(describe(err)),
  })

  const reapproveMutation = useMutation({
    mutationFn: (id: string) => reapproveWebhook(id),
    onSuccess: () => {
      setRowError('')
      refresh()
    },
    onError: (err) => setRowError(describe(err)),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteWebhook(id),
    onSuccess: () => {
      setRowError('')
      refresh()
      setPendingDelete(null)
    },
    onError: (err) => {
      setPendingDelete(null)
      setRowError(describe(err))
    },
  })

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
          <h1 className="text-2xl font-bold text-fg">Webhooks</h1>
          <p className="mt-1 text-sm text-fg-faint">
            Send ticket events to another system as an HTTP POST. Targets must be public
            addresses. When a secret is set, each delivery is signed with it:{' '}
            <code className="font-mono text-xs">X-GHD-Signature-V2</code> covers{' '}
            <code className="font-mono text-xs">X-GHD-Timestamp</code>, <code className="font-mono text-xs">X-GHD-Delivery</code> and the body. The older{' '}
            <code className="font-mono text-xs">X-GHD-Signature</code> covers the body only and is deprecated. A secret is never
            shown again once saved. The list shows each hook&apos;s most recent delivery; History shows the last 25. Failed deliveries are retried for about an hour, so a receiver may see the same event more than once: use the <code className="font-mono text-xs">X-GHD-Delivery</code> header to spot a repeat.
            A hook can be limited to tickets in chosen categories, types, items, priorities or assigned groups. An event it filters out is not a delivery, so it gets no History entry. The filter is checked again at every retry and at Redeliver, so tightening it also stops what is still waiting to be sent.
          </p>
          </div>
          <Button id={create.triggerId} className="shrink-0 pointer-coarse:min-h-11" {...create.buttonProps}>
            {!create.open && <PlusIcon className="mr-2 h-4 w-4" />}
            {create.label}
          </Button>
        </div>

        <CreateStatus message={create.status} />

        {create.open && (
        <Card {...create.panelProps}>
          <CardHeader>
            <CardTitle className="text-sm">New webhook</CardTitle>
          </CardHeader>
          <CardContent>
            <form
              aria-label="New webhook"
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                if (canSubmit(form)) createMutation.mutate()
              }}
            >
              <WebhookFields
                form={form}
                onChange={(f) => {
                  setForm(f)
                  setCreateError('')
                }}
                secretHint="Optional. At least 16 characters. Used to sign deliveries; leave it empty to send deliveries unsigned. It cannot be read back afterwards."
                categories={categories}
                groups={groups}
              />
              <div className="space-y-1">
                <label className="flex min-h-[24px] items-center gap-2 text-sm text-fg">
                  <input
                    type="checkbox"
                    checked={createEnabled}
                    aria-describedby="new-webhook-enabled-hint"
                    onChange={(e) => {
                      setCreateEnabled(e.target.checked)
                      setCreateError('')
                    }}
                  />
                  <span>Enabled</span>
                </label>
                <p id="new-webhook-enabled-hint" className="text-xs text-fg-faint">
                  A disabled hook is saved but receives no deliveries until it is enabled.
                </p>
              </div>
              {createError && <p role="alert" className="text-sm text-danger-fg">{createError}</p>}
              <div className="flex gap-2">
                <Button type="submit" size="sm" className="pointer-coarse:min-h-11" disabled={!canSubmit(form) || createMutation.isPending}>
                  <PlusIcon className="mr-2 h-4 w-4" />
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="pointer-coarse:min-h-11"
                  onClick={create.requestCancel}
                  disabled={createMutation.isPending}
                >
                  Cancel
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
        )}

        {rowError && <p role="alert" className="text-sm text-danger-fg">{rowError}</p>}

        <QueryError query={query} what="webhooks" />

        {isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : query.isError && query.data === undefined ? null : (
          <div className="overflow-x-auto rounded-lg border bg-card">
            <table className="w-full text-sm">
              <thead className="bg-subtle text-xs uppercase text-fg-faint">
                <tr>
                  <th className="px-4 py-3 text-left">URL and format</th>
                  <th className="px-4 py-3 text-left">Events</th>
                  <th className="px-4 py-3 text-left">Tickets</th>
                  <th className="px-4 py-3 text-left">Status</th>
                  <th className="px-4 py-3 text-left">Last delivery</th>
                  <th className="px-4 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {hooks.map((h) =>
                  editingId === h.id ? (
                    <EditRow
                      key={h.id}
                      hook={h}
                      onClose={() => setEditingId(null)}
                      categories={categories}
                      groups={groups}
                    />
                  ) : (
                    <Fragment key={h.id}>
                    <tr>
                      <td className="min-w-[15rem] px-4 py-3">
                        <div className="font-mono text-xs text-fg break-all">{h.url ?? h.url_masked}</div>
                        <div className="mt-1 flex flex-wrap gap-x-1 text-xs text-fg-soft">
                          <span>{formatLabel(h.payload_format)}</span>
                          {isChatFormat(h.payload_format) && customCount(h) > 0 && (
                            <>
                              <span aria-hidden="true">·</span>
                              <span className="text-fg-faint">
                                {customCount(h)} custom layout{customCount(h) === 1 ? '' : 's'}
                              </span>
                            </>
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {h.events.length === 0 || h.events.includes('*') ? (
                            <>
                              <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-fg-soft">
                                All events
                              </span>
                              {h.events.filter(isOptIn).map((e) => (
                                <span
                                  key={e}
                                  className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft"
                                >
                                  {e}
                                </span>
                              ))}
                            </>
                          ) : (
                            h.events.map((e) => (
                              <span
                                key={e}
                                className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft"
                              >
                                {e}
                              </span>
                            ))
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {filterSummary(h.filter, categories, groups).map((chip) => (
                            <span key={chip} className="rounded bg-muted px-1.5 py-0.5 text-xs text-fg-soft wrap-anywhere">
                              {chip}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={
                            h.enabled
                              ? 'rounded bg-success-soft px-1.5 py-0.5 text-xs text-success-fg-strong'
                              : 'rounded bg-muted px-1.5 py-0.5 text-xs text-fg-muted'
                          }
                        >
                          {h.enabled ? 'Enabled' : 'Disabled'}
                        </span>
                        {h.paused && (
                          <div className="mt-1">
                            <span className="rounded bg-warning-soft px-1.5 py-0.5 text-xs font-medium text-warning-fg-strong">
                              Paused
                            </span>
                            <div className="mt-0.5 text-xs text-warning-fg">
                              {h.paused_reason ?? "Its API key, or that key's owner, is no longer active"}
                            </div>
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3"><LastDelivery d={h.last_delivery} /></td>
                      <td className="px-4 py-3 text-right">
                        <div className="ml-auto grid w-max grid-cols-2 gap-2">
                          {/* Re-approving cannot lift this pause; only a new secret can. */}
                          {h.secret_unreadable ? (
                            <Button size="sm" variant="outline" className="col-span-2" onClick={() => setEditingId(h.id)}>
                              Enter a new signing secret
                            </Button>
                          ) : h.paused && (
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => reapproveMutation.mutate(h.id)}
                              disabled={reapproveMutation.isPending}
                            >
                              Re-approve
                            </Button>
                          )}
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() => toggleMutation.mutate(h)}
                            disabled={toggleMutation.isPending}
                          >
                            {h.enabled ? 'Disable' : 'Enable'}
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            aria-expanded={historyId === h.id}
                            onClick={() => setHistoryId(historyId === h.id ? null : h.id)}
                          >
                            History
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => setEditingId(h.id)}>
                            <PencilIcon className="mr-1 h-3.5 w-3.5" />
                            Edit
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
                            onClick={() => setPendingDelete(h)}
                          >
                            <Trash2Icon className="mr-1 h-3.5 w-3.5" />
                            Delete
                          </Button>
                        </div>
                      </td>
                    </tr>
                    {historyId === h.id && <HistoryRow hook={h} />}
                    </Fragment>
                  )
                )}
                {hooks.length === 0 && !query.isError && (
                  <tr>
                    <td colSpan={6} className="px-4 py-8 text-center text-fg-faint">
                      <p>
                        No webhooks yet. A webhook sends ticket events to another system as an HTTP POST.
                      </p>
                      {!create.open && (
                        <Button className="mt-3 pointer-coarse:min-h-11" {...create.buttonProps}>
                          <PlusIcon className="mr-2 h-4 w-4" />
                          Add new webhook
                        </Button>
                      )}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <ConfirmDialog {...create.discardProps} />

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => { if (!open) setPendingDelete(null) }}
        title="Delete this webhook?"
        description={
          <>
            Deliveries to <span className="break-all font-mono text-xs">{pendingDelete?.url ?? pendingDelete?.url_masked}</span>{' '}
            stop immediately. This cannot be undone.
          </>
        }
        isPending={deleteMutation.isPending}
        onConfirm={() => { if (pendingDelete) deleteMutation.mutate(pendingDelete.id) }}
      />
    </Layout>
  )
}
