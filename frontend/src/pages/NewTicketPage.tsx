import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import {
  ccFieldIndex,
  createTicket,
  listPublicCategories,
  listPublicItems,
  listPublicTypes,
  resolveFieldsForCTI,
  uploadAttachment,
} from '@/api/tickets'
import { extractError } from '@/api/client'
import { saveError, useIdempotencyKey } from '@/lib/idempotencyKey'
import { getSiteConfig } from '@/api/admin'
import { getMe } from '@/api/auth'
import { useAuthStore } from '@/store/auth'
import { mayAddCopies } from '@/lib/copyPosition'
import { Layout } from '@/components/Layout'
import { AttachmentUpload, type UploadState } from '@/components/AttachmentUpload'
import { uploadKey } from '@/lib/uploadKey'
import { RequesterPicker } from '@/components/ticket/RequesterPicker'
import { QueryError } from '@/components/QueryError'
import { CtiDescription } from '@/components/ticket/CtiDescription'
import { CCChips } from '@/components/ticket/CCChips'
import { ME, reporterFields, type Requester } from '@/components/ticket/requester'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { TextLimit } from '@/components/TextLimit'
import { isOverLimit } from '@/lib/textLimit'
import { MarkdownEditor } from '@/components/editor/MarkdownEditor'
import { Select } from '@/components/ui/select'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { Assignment } from '@/api/types'
import { overLimit } from '@/lib/fieldLimits'

const PRIORITIES = ['critical', 'high', 'medium', 'low'] as const

// The element the three selectors name in aria-describedby.
const CTI_DESCRIPTION_ID = 'cti-description'

// Staff and administrators are sent archived rows too, so they can recognise a
// classification they know from older tickets. Nobody may newly pick one (the
// server answers 400, #421), so they are listed but disabled, with the reason in
// the label rather than leaving a greyed row unexplained.
function optionLabel(row: { name: string; active: boolean }): string {
  return row.active ? row.name : `${row.name} (archived)`
}

function CustomFieldInput({
  field,
  value,
  onChange,
  disabled,
}: {
  field: Assignment
  value: string
  onChange: (v: string) => void
  disabled?: boolean
}) {
  const def = field.field_def!
  const id = `cf-${field.id}`
  switch (def.field_type) {
    case 'textarea':
      return (
        <Textarea
          id={id}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          rows={3}
          maxLength={def.effective_max_length}
        />
      )
    case 'number':
      return (
        <Input
          id={id}
          type="number"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
        />
      )
    case 'select':
      return (
        <Select id={id} value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled}>
          <option value="">Select…</option>
          {(def.options ?? []).map((opt) => (
            <option key={opt} value={opt}>{opt}</option>
          ))}
        </Select>
      )
    default:
      return (
        <Input
          id={id}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          maxLength={def.effective_max_length}
        />
      )
  }
}

export function NewTicketPage() {
  const navigate = useNavigate()
  const { user } = useAuthStore()
  const isStaffOrAdmin = user?.role === 'staff' || user?.role === 'admin'
  // The per-file limit is the instance's, which only /me carries (#673).
  const { data: me } = useQuery({ queryKey: ['me'], queryFn: getMe, retry: false })
  // Whether there is an Item selector (#711): always for staff and
  // administrators, and for a requester while an administrator has turned on
  // Show Items to registered users, which /me reports. Absent (an older server, or
  // /me not yet answered) is off, the form a requester has always had.
  const canChooseItem = isStaffOrAdmin || (me?.can_choose_item ?? user?.can_choose_item ?? false)

  const [subject, setSubject] = useState('')
  const [description, setDescription] = useState('')
  const [categoryId, setCategoryId] = useState('')
  const [typeId, setTypeId] = useState('')
  const [itemId, setItemId] = useState('')
  const [priority, setPriority] = useState<'medium' | 'critical' | 'high' | 'low'>('medium')
  const [customFieldValues, setCustomFieldValues] = useState<Record<string, string>>({})
  const [files, setFiles] = useState<File[]>([])
  const [uploadStates, setUploadStates] = useState<Record<string, UploadState> | undefined>()
  const [requester, setRequester] = useState<Requester>(ME)
  // "phone" is only meaningful when filing for someone else (#130); it is
  // kept while the requester changes and dropped at submit if that goes back
  // to Me.
  const [channel, setChannel] = useState<'web' | 'phone'>('web')
  const [error, setError] = useState('')
  // Copy recipients (WP-23). A refused create names the chip at fault, which is
  // marked instead of the page-level error.
  const [ccs, setCcs] = useState<string[]>([])
  const [ccError, setCcError] = useState<{ index: number; message: string }>()
  const [submitting, setSubmitting] = useState(false)
  // Set only when the ticket was filed and something did not go with it. The
  // form has done its work, so it stays locked and says what is missing.
  const [created, setCreated] = useState<{ id: string; unsaved: string[]; uploadsFailed: boolean } | null>(null)
  // One key per ticket: a resubmit of the same form is a retry and the server
  // returns the ticket the first one made; a changed form gets a new key.
  const idem = useIdempotencyKey()

  // One set of endpoints for everybody. They answer according to who is
  // asking: active rows for a guest or a reporting user, the whole tree for
  // staff and administrators, which is what DESIGN.md's role table says.
  //
  // This used to pick a different endpoint by role — /admin/categories for
  // staff — and that route is wrapped in RequireRole(admin). Staff got 403,
  // the query failed, `categories` fell back to [] and the picker was empty.
  // A category is required, so a staff member could not file a ticket at
  // all, and the same 403 emptied the type and item pickers behind it.
  const categoriesQuery = useQuery({
    queryKey: ['public-categories'],
    queryFn: listPublicCategories,
  })
  const categories = categoriesQuery.data ?? []

  const { data: types = [] } = useQuery({
    queryKey: ['public-types', categoryId],
    queryFn: () => listPublicTypes(categoryId),
    enabled: !!categoryId,
  })

  // Items are asked for only where the form has an Item selector: staff and
  // administrators, and requesters while the setting is on (#711). The endpoint
  // would answer either way; there is just nothing to show it in.
  const { data: items = [] } = useQuery({
    queryKey: ['public-items', categoryId, typeId],
    queryFn: () => listPublicItems(categoryId, typeId),
    enabled: canChooseItem && !!categoryId && !!typeId,
  })

  const { data: ctiFields = [] } = useQuery({
    queryKey: ['ctiFieldsResolved', categoryId, typeId, itemId],
    queryFn: () => resolveFieldsForCTI({
      category_id: categoryId,
      type_id: typeId || undefined,
      item_id: (canChooseItem && itemId) ? itemId : undefined,
    }),
    enabled: !!categoryId,
  })
  // The copy field is offered only while copy recipients are on (/site).
  const { data: site } = useQuery({
    queryKey: ['site-config'],
    queryFn: getSiteConfig,
    retry: false,
  })

  // The resolver keeps inactive fields (the ticket page needs them), but the
  // server refuses every write to one, so the form must not offer it. This also
  // keeps a required inactive field from blocking submit.
  const visibleFields = ctiFields.filter((f) => f.visible_on_new && f.field_def?.active)

  // The chosen rows, for the description beneath the chooser. Without an Item
  // selector the itemId is always ''.
  const chosenCategory = categories.find((c) => c.id === categoryId)
  const chosenType = types.find((t) => t.id === typeId)
  const chosenItem = items.find((i) => i.id === itemId)

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    setCcError(undefined)
    if (!subject.trim()) { setError('Subject is required'); return }
    if (!categoryId) { setError('Category is required'); return }
    if (isOverLimit(description)) { setError('The description is too long. Shorten it to send.'); return }

    // Validate required custom fields.
    for (const f of visibleFields) {
      if (f.required_on_new && !customFieldValues[f.field_def_id]) {
        setError(`${f.field_def?.name ?? 'A required field'} is required`)
        return
      }
      // maxlength counts UTF-16 units and a paste can get past it; this is the
      // exact check, and the server holds the same limit.
      const tooLong = overLimit(f.field_def?.name ?? 'A field', customFieldValues[f.field_def_id] ?? '', f.field_def?.effective_max_length)
      if (tooLong) {
        setError(tooLong)
        return
      }
    }

    // Only staff and administrators choose a requester; the server refuses it
    // from anybody else, so a requester's form never sends one.
    const who = isStaffOrAdmin ? reporterFields(requester) : { fields: {} }
    if ('error' in who) { setError(who.error); return }

    setSubmitting(true)
    try {
      const request = {
        ...who.fields,
        ...(isStaffOrAdmin && requester.mode !== 'me' && channel === 'phone'
          ? { source_channel: 'phone' as const }
          : {}),
        subject,
        description,
        category_id: categoryId,
        type_id: typeId || undefined,
        item_id: canChooseItem ? (itemId || undefined) : undefined,
        priority: isStaffOrAdmin ? priority : undefined,
        custom_fields: Object.keys(customFieldValues).length > 0 ? customFieldValues : undefined,
        cc: mayAddCopies(site, isStaffOrAdmin) && ccs.length > 0 ? ccs : undefined,
      }
      const t = await createTicket(request, idem.keyFor(request))
      idem.renew()

      // A value can be dropped when a field changed after this form loaded.
      const unsaved = (t.warnings ?? [])
        .filter((w) => w.field === 'custom_fields')
        .map((w) => ctiFields.find((f) => f.field_def_id === w.field_id)?.field_def?.name ?? 'A custom field')

      // Upload attachments one by one.
      const initial: Record<string, UploadState> = {}
      for (const [i, f] of files.entries()) initial[uploadKey(f, i)] = { status: 'pending' }
      if (files.length > 0) setUploadStates(initial)

      let uploadsFailed = false
      for (const [i, f] of files.entries()) {
        const key = uploadKey(f, i)
        setUploadStates((prev) => ({ ...prev!, [key]: { status: 'uploading' } }))
        try {
          await uploadAttachment(t.id, f)
          setUploadStates((prev) => ({ ...prev!, [key]: { status: 'done' } }))
        } catch (err) {
          uploadsFailed = true
          setUploadStates((prev) => ({
            ...prev!,
            [key]: { status: 'error', error: extractError(err) },
          }))
        }
      }

      if (uploadsFailed || unsaved.length > 0) setCreated({ id: t.id, unsaved, uploadsFailed })
      else navigate({ to: '/tickets/$id', params: { id: t.id } })
    } catch (err) {
      const index = ccFieldIndex(err)
      if (index !== undefined) setCcError({ index, message: extractError(err) })
      else setError(saveError(err))
    } finally {
      setSubmitting(false)
    }
  }

  const locked = !!uploadStates || created !== null

  return (
    <Layout>
      <div className="max-w-2xl space-y-6">
        <h1 className="text-2xl font-bold text-fg">New Ticket</h1>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Ticket details</CardTitle>
          </CardHeader>
          <CardContent>
            <form onSubmit={handleSubmit} className="space-y-5">
              {isStaffOrAdmin && (
                <RequesterPicker value={requester} onChange={setRequester} disabled={locked} />
              )}
              {isStaffOrAdmin && requester.mode !== 'me' && (
                <fieldset className="space-y-2">
                  <legend className="text-sm font-medium text-fg-soft">How did this reach you?</legend>
                  <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm text-fg-soft">
                    <label className="flex items-center gap-1.5">
                      <input
                        type="radio"
                        name="source-channel"
                        checked={channel === 'web'}
                        onChange={() => setChannel('web')}
                        disabled={locked}
                      />
                      Web
                    </label>
                    <label className="flex items-center gap-1.5">
                      <input
                        type="radio"
                        name="source-channel"
                        checked={channel === 'phone'}
                        onChange={() => setChannel('phone')}
                        disabled={locked}
                      />
                      Phone call
                    </label>
                  </div>
                </fieldset>
              )}

              <div className="space-y-1">
                <Label htmlFor="subject">Subject *</Label>
                <Input
                  id="subject"
                  value={subject}
                  onChange={(e) => setSubject(e.target.value)}
                  placeholder="Short summary of the issue"
                  disabled={locked}
                  required
                />
              </div>

              <div className="space-y-1">
                <Label id="description-label">Description</Label>
                <MarkdownEditor
                  value={description}
                  onChange={setDescription}
                  labelId="description-label"
                  placeholder="Full details of the request or issue"
                  disabled={locked}
                />
                <TextLimit value={description} />
              </div>

              {/* The chooser and the text beneath it are one child of the form, so an
                  empty description leaves no gap. */}
              <div>
                <div className={`grid grid-cols-1 gap-4 ${canChooseItem ? 'md:grid-cols-3' : 'md:grid-cols-2'}`}>
                  <div className="space-y-1">
                    <Label htmlFor="category">Category *</Label>
                    <Select
                      id="category"
                      aria-describedby={CTI_DESCRIPTION_ID}
                      value={categoryId}
                      onChange={(e) => {
                        setCategoryId(e.target.value)
                        setTypeId('')
                        setItemId('')
                        setCustomFieldValues({})
                      }}
                      disabled={locked}
                    >
                      <option value="">Select…</option>
                      {categories.map((c) => (
                        <option key={c.id} value={c.id} disabled={!c.active}>{optionLabel(c)}</option>
                      ))}
                    </Select>
                    <QueryError query={categoriesQuery} what="the categories" />
                  </div>

                  <div className="space-y-1">
                    <Label htmlFor="type">Type</Label>
                    <Select
                      id="type"
                      aria-describedby={CTI_DESCRIPTION_ID}
                      value={typeId}
                      onChange={(e) => {
                        setTypeId(e.target.value)
                        setItemId('')
                        setCustomFieldValues({})
                      }}
                      disabled={locked || !categoryId || types.length === 0}
                    >
                      <option value="">Select…</option>
                      {types.map((t) => (
                        <option key={t.id} value={t.id} disabled={!t.active}>{optionLabel(t)}</option>
                      ))}
                    </Select>
                  </div>

                  {canChooseItem && (
                    <div className="space-y-1">
                      <Label htmlFor="item">Item</Label>
                      <Select
                        id="item"
                        aria-describedby={CTI_DESCRIPTION_ID}
                        value={itemId}
                        onChange={(e) => { setItemId(e.target.value); setCustomFieldValues({}) }}
                        disabled={locked || !typeId || items.length === 0}
                      >
                        <option value="">Select…</option>
                        {items.map((i) => (
                          <option key={i.id} value={i.id} disabled={!i.active}>{optionLabel(i)}</option>
                        ))}
                      </Select>
                    </div>
                  )}
                </div>
                <CtiDescription id={CTI_DESCRIPTION_ID} category={chosenCategory} type={chosenType} item={chosenItem} />
              </div>

              {isStaffOrAdmin && (
                <div className="space-y-1 max-w-xs">
                  <Label htmlFor="priority">Priority</Label>
                  <Select
                    id="priority"
                    value={priority}
                    onChange={(e) => setPriority(e.target.value as typeof priority)}
                    disabled={locked}
                  >
                    {PRIORITIES.map((p) => (
                      <option key={p} value={p}>{p.charAt(0).toUpperCase() + p.slice(1)}</option>
                    ))}
                  </Select>
                </div>
              )}

              {visibleFields.length > 0 && (
                <div className="space-y-4">
                  <div className="border-t border-border" />
                  {visibleFields.map((f) => (
                    <div key={f.id} className="space-y-1">
                      <Label htmlFor={`cf-${f.id}`}>
                        {f.field_def?.name}
                        {f.required_on_new && <span className="ml-0.5 text-danger-fg"> *</span>}
                      </Label>
                      <CustomFieldInput
                        field={f}
                        value={customFieldValues[f.field_def_id] ?? ''}
                        onChange={(v) =>
                          setCustomFieldValues((prev) => ({ ...prev, [f.field_def_id]: v }))
                        }
                        disabled={locked}
                      />
                    </div>
                  ))}
                </div>
              )}

              {mayAddCopies(site, isStaffOrAdmin) && (
                <CCChips
                  value={ccs}
                  onChange={setCcs}
                  max={site?.ticket_cc_max_per_ticket}
                  errorIndex={ccError?.index}
                  errorMessage={ccError?.message}
                  disabled={locked}
                />
              )}

              <div className="space-y-1">
                <Label>Attachments</Label>
                <AttachmentUpload
                  files={files}
                  onChange={setFiles}
                  uploadStates={uploadStates}
                  disabled={locked}
                  maxBytes={me?.attachment_max_bytes ?? user?.attachment_max_bytes}
                  allowedTypes={me?.attachment_allowed_types ?? user?.attachment_allowed_types}
                />
              </div>

              {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}

              {created && (
                <div role="alert" className="rounded-md bg-warning-soft border border-warning-border p-3 text-sm space-y-1">
                  <p className="text-warning-fg-strong font-medium">The ticket was created.</p>
                  {created.uploadsFailed && <p>Some files failed to upload.</p>}
                  {created.unsaved.length > 0 && (
                    <p className="wrap-anywhere">These fields were not saved: {created.unsaved.join(', ')}.</p>
                  )}
                  <button
                    type="button"
                    className="text-link underline hover:no-underline"
                    onClick={() => navigate({ to: '/tickets/$id', params: { id: created.id } })}
                  >
                    View ticket
                  </button>
                </div>
              )}

              {!created && (
                <div className="flex gap-3">
                  <Button type="submit" disabled={submitting || locked || isOverLimit(description)}>
                    {submitting
                      ? 'Submitting…'
                      : locked
                      ? 'Uploading files…'
                      : 'Submit ticket'}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => navigate({ to: '/tickets', search: { status: undefined, reporter: undefined } })}
                    disabled={submitting || locked}
                  >
                    Cancel
                  </Button>
                </div>
              )}
            </form>
          </CardContent>
        </Card>
      </div>
    </Layout>
  )
}
