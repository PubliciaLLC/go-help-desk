import { useId, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import {
  listCannedResponses,
  createCannedResponse,
  updateCannedResponse,
  deleteCannedResponse,
  listCategories,
  listTypes,
} from '@/api/admin'
import { extractError } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Select } from '@/components/ui/select'
import { Label } from '@/components/ui/label'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useCreateDisclosure } from '@/components/admin/useCreateDisclosure'
import { CreateStatus } from '@/components/admin/CreateStatus'
import { Spinner } from '@/components/ui/spinner'
import { PlusIcon, PencilIcon, Trash2Icon } from 'lucide-react'
import type { Category, CannedResponse } from '@/api/types'

// ── Shared form state/fields ──────────────────────────────────────────────────

interface FormState {
  name: string
  body: string
  categoryId: string
  typeId: string
  sortOrder: string
}

const emptyForm: FormState = { name: '', body: '', categoryId: '', typeId: '', sortOrder: '0' }

function toInput(f: FormState) {
  return {
    name: f.name.trim(),
    body: f.body,
    category_id: f.categoryId || null,
    type_id: f.categoryId ? f.typeId || null : null,
    sort_order: Number(f.sortOrder) || 0,
  }
}

function CannedResponseFields({
  form,
  onChange,
  categories,
}: {
  form: FormState
  onChange: (f: FormState) => void
  categories: Category[]
}) {
  // Each control is labelled by its visible label, so a screen reader names it.
  const uid = useId()
  const { data: types = [] } = useQuery({
    queryKey: ['admin', 'types', form.categoryId],
    queryFn: () => listTypes(form.categoryId),
    enabled: !!form.categoryId,
  })

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-3 gap-3">
        <div className="col-span-2 space-y-1">
          <Label htmlFor={`${uid}-name`} className="text-xs">Name</Label>
          <Input
            id={`${uid}-name`}
            placeholder="e.g. Password reset instructions"
            value={form.name}
            onChange={(e) => onChange({ ...form, name: e.target.value })}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor={`${uid}-sort`} className="text-xs">Sort order</Label>
          <Input
            id={`${uid}-sort`}
            type="number"
            value={form.sortOrder}
            onChange={(e) => onChange({ ...form, sortOrder: e.target.value })}
          />
        </div>
      </div>
      <div className="space-y-1">
        <Label htmlFor={`${uid}-body`} className="text-xs">Body</Label>
        <Textarea
          id={`${uid}-body`}
          placeholder="Reply text staff can insert into a ticket reply"
          rows={4}
          value={form.body}
          onChange={(e) => onChange({ ...form, body: e.target.value })}
        />
        <p className="text-xs text-fg-faint">Markdown in the text is applied when it is inserted.</p>
      </div>
      <div className="grid grid-cols-2 gap-3">
        <div className="space-y-1">
          <Label htmlFor={`${uid}-category`} className="text-xs">Category</Label>
          <Select
            id={`${uid}-category`}
            value={form.categoryId}
            onChange={(e) => onChange({ ...form, categoryId: e.target.value, typeId: '' })}
          >
            <option value="">Global (all categories)</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>{c.name}</option>
            ))}
          </Select>
        </div>
        <div className="space-y-1">
          <Label htmlFor={`${uid}-type`} className="text-xs">Type</Label>
          <Select
            id={`${uid}-type`}
            value={form.typeId}
            onChange={(e) => onChange({ ...form, typeId: e.target.value })}
            disabled={!form.categoryId}
          >
            <option value="">Whole category (all types)</option>
            {types.map((t) => (
              <option key={t.id} value={t.id}>{t.name}</option>
            ))}
          </Select>
        </div>
      </div>
    </div>
  )
}

// ── Edit row ───────────────────────────────────────────────────────────────────

function EditRow({
  response,
  categories,
  onCancel,
}: {
  response: CannedResponse
  categories: Category[]
  onCancel: () => void
}) {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>({
    name: response.name,
    body: response.body,
    categoryId: response.category_id ?? '',
    typeId: response.type_id ?? '',
    sortOrder: String(response.sort_order),
  })
  const [error, setError] = useState('')

  const updateMutation = useMutation({
    mutationFn: () => updateCannedResponse(response.id, toInput(form)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['admin', 'canned-responses'] })
      onCancel()
    },
    onError: (err) => setError(extractError(err)),
  })

  return (
    <tr>
      <td colSpan={5} className="px-4 py-4 bg-subtle">
        <div className="space-y-3">
          <CannedResponseFields form={form} onChange={setForm} categories={categories} />
          {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
          <div className="flex gap-2">
            <Button
              size="sm"
              onClick={() => updateMutation.mutate()}
              disabled={!form.name.trim() || updateMutation.isPending}
            >
              {updateMutation.isPending ? 'Saving…' : 'Save'}
            </Button>
            <Button size="sm" variant="outline" onClick={onCancel}>
              Cancel
            </Button>
          </div>
        </div>
      </td>
    </tr>
  )
}

// ── Page ──────────────────────────────────────────────────────────────────────

export function CannedResponsesPage() {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(emptyForm)
  const [createError, setCreateError] = useState('')
  const [editingId, setEditingId] = useState<string | null>(null)
  const [pendingDelete, setPendingDelete] = useState<CannedResponse | null>(null)

  const responsesQuery = useQuery({
    queryKey: ['admin', 'canned-responses'],
    queryFn: listCannedResponses,
  })
  const { data: responses = [] } = responsesQuery

  const { data: categories = [] } = useQuery({
    queryKey: ['admin', 'categories'],
    queryFn: listCategories,
  })

  // Resolve type names for the scope column. We only need types for the
  // categories actually referenced by a category+type-scoped response, so
  // fetch just those rather than every type in the system.
  const categoryIdsNeedingTypes = Array.from(
    new Set(responses.filter((r) => r.category_id && r.type_id).map((r) => r.category_id as string))
  ).sort()

  const { data: typesByCategory = {} } = useQuery({
    queryKey: ['admin', 'canned-responses', 'types-by-category', categoryIdsNeedingTypes],
    queryFn: async () => {
      const entries = await Promise.all(
        categoryIdsNeedingTypes.map(async (id) => [id, await listTypes(id)] as const)
      )
      return Object.fromEntries(entries)
    },
    enabled: categoryIdsNeedingTypes.length > 0,
  })

  const categoryName = (id?: string) => categories.find((c) => c.id === id)?.name ?? id
  const typeName = (categoryId: string, typeId: string) =>
    typesByCategory[categoryId]?.find((t) => t.id === typeId)?.name ?? typeId

  function scopeLabel(r: CannedResponse): string {
    if (!r.category_id) return 'Global'
    if (!r.type_id) return categoryName(r.category_id) ?? r.category_id
    return `${categoryName(r.category_id)} > ${typeName(r.category_id, r.type_id)}`
  }

  function bodyPreview(body: string): string {
    const oneLine = body.replace(/\s+/g, ' ').trim()
    return oneLine.length > 80 ? `${oneLine.slice(0, 80)}…` : oneLine
  }

  const createMutation = useMutation({
    mutationFn: () => createCannedResponse(toInput(form)),
    onSuccess: () => {
      setForm(emptyForm)
      setCreateError('')
      create.done('Canned response created')
      qc.invalidateQueries({ queryKey: ['admin', 'canned-responses'] })
    },
    onError: (err) => setCreateError(extractError(err)),
  })

  const create = useCreateDisclosure({
    addLabel: 'Add new canned response',
    discard: () => {
      setForm(emptyForm)
      setCreateError('')
    },
    isDirty: () => JSON.stringify(form) !== JSON.stringify(emptyForm),
    busy: createMutation.isPending,
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteCannedResponse(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['admin', 'canned-responses'] })
      setPendingDelete(null)
    },
  })

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-2xl font-bold text-fg">Canned Responses</h1>
            <p className="mt-1 text-sm text-fg-faint">
              Reusable reply templates staff insert into ticket replies. Admins manage them here.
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
            <CardTitle className="text-sm">Add canned response</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            <CannedResponseFields form={form} onChange={setForm} categories={categories} />
            {createError && <p role="alert" className="text-sm text-danger-fg">{createError}</p>}
            <div className="flex gap-2">
              <Button
                size="sm"
                className="pointer-coarse:min-h-11"
                onClick={() => createMutation.mutate()}
                disabled={!form.name.trim() || createMutation.isPending}
              >
                <PlusIcon className="mr-2 h-4 w-4" />
                {createMutation.isPending ? 'Adding…' : 'Add'}
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="pointer-coarse:min-h-11"
                onClick={create.requestCancel}
                disabled={createMutation.isPending}
              >
                Cancel
              </Button>
            </div>
          </CardContent>
        </Card>
        )}

        <QueryError query={responsesQuery} what="canned responses" />
        {responsesQuery.isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : responsesQuery.data !== undefined && (
          <div className="rounded-lg border bg-card overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="bg-subtle text-xs text-fg-faint uppercase">
                <tr>
                  <th className="px-4 py-3 text-left">Name</th>
                  <th className="px-4 py-3 text-left">Body</th>
                  <th className="px-4 py-3 text-left">Scope</th>
                  <th className="px-4 py-3 text-left">Sort order</th>
                  <th className="px-4 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {responses.map((r) =>
                  editingId === r.id ? (
                    <EditRow
                      key={r.id}
                      response={r}
                      categories={categories}
                      onCancel={() => setEditingId(null)}
                    />
                  ) : (
                    <tr key={r.id}>
                      <td className="px-4 py-3 font-medium text-fg wrap-anywhere">{r.name}</td>
                      {/* Cut at 80 characters, so the whole body is on hover. */}
                      <td className="px-4 py-3 text-fg-faint wrap-anywhere" title={r.body}>{bodyPreview(r.body)}</td>
                      <td className="px-4 py-3 text-fg-faint wrap-anywhere">{scopeLabel(r)}</td>
                      <td className="px-4 py-3 text-fg-faint">{r.sort_order}</td>
                      <td className="px-4 py-3 text-right">
                        <div className="flex justify-end gap-2">
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() => setEditingId(r.id)}
                          >
                            <PencilIcon className="mr-1 h-3.5 w-3.5" />
                            Edit
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            className="text-danger-fg border-danger-border hover:bg-danger-soft hover:text-danger-fg-strong"
                            onClick={() => setPendingDelete(r)}
                          >
                            <Trash2Icon className="mr-1 h-3.5 w-3.5" />
                            Delete
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                )}
                {responses.length === 0 && (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-fg-faint">
                      <p>
                        No canned responses yet. A canned response is a reply template that staff insert into a ticket reply.
                      </p>
                      {!create.open && (
                        <Button className="mt-3 pointer-coarse:min-h-11" {...create.buttonProps}>
                          <PlusIcon className="mr-2 h-4 w-4" />
                          Add new canned response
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
        title={`Delete canned response "${pendingDelete?.name ?? ''}"?`}
        description="Staff will no longer be able to insert this response into replies."
        confirmLabel="Delete"
        isPending={deleteMutation.isPending}
        onConfirm={() => { if (pendingDelete) deleteMutation.mutate(pendingDelete.id) }}
      />
    </Layout>
  )
}
