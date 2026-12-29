import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listPublicCategories, listPublicItems, listPublicTypes } from '@/api/tickets'
import { getSiteConfig } from '@/api/admin'
import { createGuestTicket, listGuestFields } from '@/api/guest'
import type { GuestField } from '@/api/types'
import { overLimit } from '@/lib/fieldLimits'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { TextLimit } from '@/components/TextLimit'
import { QueryError } from '@/components/QueryError'
import { CtiDescription } from '@/components/ticket/CtiDescription'
import { isOverLimit } from '@/lib/textLimit'
import { MarkdownEditor } from '@/components/editor/MarkdownEditor'
import { Select } from '@/components/ui/select'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

interface SuccessInfo {
  trackingNumber: string
  // Set when the ticket was filed but some details could not be saved.
  notice?: string
}

function GuestFieldInput({
  field,
  value,
  onChange,
}: {
  field: GuestField
  value: string
  onChange: (v: string) => void
}) {
  const id = `cf-${field.id}`
  switch (field.field_type) {
    case 'textarea':
      return <Textarea id={id} value={value} onChange={(e) => onChange(e.target.value)} rows={3} maxLength={field.max_length} />
    case 'number':
      return <Input id={id} type="number" value={value} onChange={(e) => onChange(e.target.value)} />
    case 'select':
      return (
        <Select id={id} value={value} onChange={(e) => onChange(e.target.value)}>
          <option value="">Select…</option>
          {(field.options ?? []).map((opt) => (
            <option key={opt} value={opt}>{opt}</option>
          ))}
        </Select>
      )
    default:
      return <Input id={id} value={value} onChange={(e) => onChange(e.target.value)} maxLength={field.max_length} />
  }
}

// A line under a selector while its list is loading, when it could not be
// loaded (which would otherwise look like a category with nothing in it), and
// when it loaded and is empty, with a real button to ask again. `asked` is
// whether there is anything to ask for yet.
function ListHint({
  query,
  name,
  asked,
  none,
}: {
  query: { isLoading: boolean; isError: boolean; isSuccess: boolean; data?: unknown[]; refetch: () => unknown }
  name: string
  asked: boolean
  none: string
}) {
  if (!asked) return null
  if (query.isLoading) {
    return <p role="status" className="text-xs text-fg-faint">Loading {name}…</p>
  }
  if (query.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-2 text-xs text-danger-fg">
        <span>The {name} could not be loaded; you can still send the request without.</span>
        <Button type="button" variant="outline" size="sm" onClick={() => query.refetch()}>
          Retry
        </Button>
      </div>
    )
  }
  if (query.isSuccess && (query.data ?? []).length === 0) {
    return <p className="text-xs text-fg-faint">{none}</p>
  }
  return null
}

export function GuestTicketPage() {
  const [subject, setSubject] = useState('')
  const [description, setDescription] = useState('')
  const [categoryId, setCategoryId] = useState('')
  const [typeId, setTypeId] = useState('')
  const [itemId, setItemId] = useState('')
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({})
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [phone, setPhone] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [success, setSuccess] = useState<SuccessInfo | null>(null)

  const categoriesQuery = useQuery({
    queryKey: ['public-categories'],
    queryFn: listPublicCategories,
  })
  const categories = categoriesQuery.data ?? []

  // Which levels below the category this instance shows a guest (#711): the
  // Type while guests_show_types, the Item under it while guests_show_items. Off,
  // absent or not yet answered is the category-only form, and no list below the
  // category is asked for: the server answers those with nothing anyway. An Item
  // without a Type is not shown: an item hangs under a type.
  const { data: site } = useQuery({ queryKey: ['site-config'], queryFn: getSiteConfig, retry: false })
  const showTypes = site?.guests_show_types === true
  const showItems = showTypes && site?.guests_show_items === true

  // The lists say when they are loading or could not be, so a failure does not
  // look like a category with no types. The form still files under what is chosen.
  // The key says whose list this is: a signed-in staff member on /submit would
  // otherwise be served the archived rows the staff form cached under the same
  // key.
  const typesQuery = useQuery({
    queryKey: ['public-types', 'guest', categoryId],
    queryFn: () => listPublicTypes(categoryId),
    enabled: showTypes && !!categoryId,
  })
  const types = typesQuery.data ?? []
  const itemsQuery = useQuery({
    queryKey: ['public-items', 'guest', categoryId, typeId],
    queryFn: () => listPublicItems(categoryId, typeId),
    enabled: showItems && !!categoryId && !!typeId,
  })
  const items = itemsQuery.data ?? []

  // The custom fields an administrator chose to offer visitors under this
  // category (#627), and only those: the server tells this form which they are
  // and refuses any other key. This form asked for every field once and threw
  // the answers away on submit, which could also stop a visitor filing over a
  // field the server never took; it was removed, and is back only because the
  // server now decides what a guest may fill.
  //
  // The form does not go on without the list. The lookup is throttled (429) and
  // can fail like any request, and a form that carried on would show no fields
  // and then be refused for a required one it never offered, with nothing to
  // fill in. So a failure says so and offers a retry, and submit waits until the
  // fields are known.
  const fieldsQuery = useQuery({
    queryKey: ['guest-fields', categoryId],
    queryFn: () => listGuestFields(categoryId),
    enabled: !!categoryId,
    retry: false,
  })
  const guestFields = fieldsQuery.data ?? []
  const fieldsPending = !!categoryId && !fieldsQuery.isSuccess

  function chooseCategory(id: string) {
    setCategoryId(id)
    setTypeId('')
    setItemId('')
    // Another category may not offer these fields, and the server refuses a
    // field it did not offer, so nothing typed for one is carried to the next.
    setFieldValues({})
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    if (!subject.trim()) { setError('Subject is required'); return }
    if (!categoryId) { setError('Category is required'); return }
    if (!name.trim()) { setError('Name is required'); return }
    if (!email.trim()) { setError('Email is required'); return }
    if (isOverLimit(description)) { setError('The description is too long. Shorten it to send.'); return }
    if (fieldsPending) return // the button is disabled; this covers Enter in a field

    const customFields: Record<string, string> = {}
    for (const f of guestFields) {
      const v = fieldValues[f.id] ?? ''
      // maxlength counts UTF-16 units and a paste can get past it, so the exact
      // check is made here; the server holds the same limit.
      const tooLong = overLimit(f.name, v, f.max_length)
      if (tooLong) { setError(tooLong); return }
      if (v.trim()) customFields[f.id] = v
      else if (f.required) { setError(`${f.name} is required`); return }
    }

    setLoading(true)
    try {
      // The guest endpoint, not the authenticated one. This page posted to
      // /tickets for as long as it has existed, which sits behind a role check,
      // so every submission from a visitor answered 401.
      let notice: string | undefined
      const trackingNumber = await createGuestTicket({
        subject,
        description,
        category_id: categoryId,
        type_id: showTypes ? (typeId || undefined) : undefined,
        item_id: showItems ? (itemId || undefined) : undefined,
        guest_name: name.trim(),
        guest_email: email.trim(),
        guest_phone: phone.trim() || undefined,
        custom_fields: Object.keys(customFields).length > 0 ? customFields : undefined,
      }, (n) => { notice = n })
      setSuccess({ trackingNumber, notice })
    } catch (err) {
      setError(extractError(err))
    } finally {
      setLoading(false)
    }
  }

  if (success) {
    return (
      <div className="min-h-screen bg-canvas flex items-center justify-center p-4">
        <div className="max-w-md w-full">
          <Card>
            <CardHeader>
              <CardTitle className="text-lg text-success-fg">Ticket submitted</CardTitle>
            </CardHeader>
            <CardContent className="space-y-3 text-sm text-fg-soft">
              <p>
                Your request has been received. Your tracking number is:
              </p>
              <p className="text-center text-2xl font-mono font-bold tracking-widest text-fg">
                {success.trackingNumber}
              </p>
              {success.notice && (
                <p role="status" className="rounded-md border border-warning-border bg-warning-soft p-3 text-warning-fg-strong">
                  {success.notice}
                </p>
              )}
              <p className="text-fg-faint">
                We have emailed you a link to follow the ticket. Keep this
                number too — with your email address it will get you a fresh
                link if you lose the first one.
              </p>
              <Button
                type="button"
                variant="outline"
                className="w-full mt-2"
                onClick={() => {
                  setSuccess(null)
                  setSubject('')
                  setDescription('')
                  chooseCategory('')
                  setName('')
                  setEmail('')
                  setPhone('')
                }}
              >
                Submit another ticket
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-canvas flex items-start justify-center p-4 pt-12">
      <div className="max-w-lg w-full space-y-6">
        <div>
          <h1 className="text-2xl font-bold text-fg">Submit a request</h1>
          <p className="mt-1 text-sm text-fg-faint">
            Fill out the form below and we will get back to you shortly.
          </p>
        </div>

        <Card>
          <CardContent className="pt-6">
            <form onSubmit={handleSubmit} className="space-y-5">
              {/* Contact info */}
              <div className="grid grid-cols-2 gap-4">
                <div className="space-y-1">
                  <Label htmlFor="name">Name *</Label>
                  <Input
                    id="name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="Your full name"
                    required
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="email">Email *</Label>
                  <Input
                    id="email"
                    type="email"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    placeholder="you@example.com"
                    required
                  />
                </div>
              </div>

              <div className="space-y-1">
                <Label htmlFor="phone">Phone <span className="text-fg-faint font-normal">(optional)</span></Label>
                <Input
                  id="phone"
                  type="tel"
                  value={phone}
                  onChange={(e) => setPhone(e.target.value)}
                  placeholder="+1 555 000 0000"
                />
              </div>

              <hr className="border-border" />

              {/* Ticket details */}
              <div className="space-y-1">
                <Label htmlFor="subject">Subject *</Label>
                <Input
                  id="subject"
                  value={subject}
                  onChange={(e) => setSubject(e.target.value)}
                  placeholder="Short summary of the issue"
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
                />
                <TextLimit value={description} />
              </div>

              {/* The chooser and the text beneath it are one child of the form,
                  so an empty description leaves no gap. */}
              <div>
                <div className="space-y-4">
                  <div className="space-y-1">
                    <Label htmlFor="category">Category *</Label>
                    <Select
                      id="category"
                      aria-describedby="cti-description"
                      value={categoryId}
                      onChange={(e) => chooseCategory(e.target.value)}
                    >
                      <option value="">Select…</option>
                      {categories.map((c) => (
                        <option key={c.id} value={c.id}>{c.name}</option>
                      ))}
                    </Select>
                    <QueryError query={categoriesQuery} what="the categories" />
                  </div>

                  {showTypes && (
                    <div className="space-y-1">
                      <Label htmlFor="type">Type</Label>
                      <Select
                        id="type"
                        aria-describedby="cti-description"
                        value={typeId}
                        onChange={(e) => { setTypeId(e.target.value); setItemId('') }}
                        disabled={!categoryId || types.length === 0}
                      >
                        <option value="">Select…</option>
                        {types.map((t) => (
                          <option key={t.id} value={t.id}>{t.name}</option>
                        ))}
                      </Select>
                      <ListHint query={typesQuery} name="types" asked={!!categoryId} none="No types for this category." />
                    </div>
                  )}
                  {showItems && (
                    <div className="space-y-1">
                      <Label htmlFor="item">Item</Label>
                      <Select
                        id="item"
                        aria-describedby="cti-description"
                        value={itemId}
                        onChange={(e) => setItemId(e.target.value)}
                        disabled={!typeId || items.length === 0}
                      >
                        <option value="">Select…</option>
                        {items.map((i) => (
                          <option key={i.id} value={i.id}>{i.name}</option>
                        ))}
                      </Select>
                      <ListHint query={itemsQuery} name="items" asked={!!typeId} none="No items for this type." />
                    </div>
                  )}
                </div>
                {/* Public: this is the text of a row any visitor can open. */}
                <CtiDescription
                  id="cti-description"
                  category={categories.find((c) => c.id === categoryId)}
                  type={types.find((t) => t.id === typeId)}
                  item={items.find((i) => i.id === itemId)}
                />
              </div>

              {guestFields.map((f) => (
                <div key={f.id} className="space-y-1">
                  <Label htmlFor={`cf-${f.id}`}>
                    {f.name}
                    {f.required && <span className="ml-0.5 text-danger-fg"> *</span>}
                  </Label>
                  <GuestFieldInput
                    field={f}
                    value={fieldValues[f.id] ?? ''}
                    onChange={(v) => setFieldValues((prev) => ({ ...prev, [f.id]: v }))}
                  />
                </div>
              ))}

              {fieldsQuery.isError && (
                <div role="alert" className="space-y-2 text-sm text-danger-fg">
                  <p>The extra questions for this category could not be loaded. Try again in a moment.</p>
                  <Button type="button" variant="outline" size="sm" onClick={() => fieldsQuery.refetch()}>
                    Try again
                  </Button>
                </div>
              )}

              {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}

              <Button type="submit" className="w-full" disabled={loading || fieldsPending || isOverLimit(description)}>
                {loading ? 'Submitting…' : 'Submit request'}
              </Button>
            </form>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
