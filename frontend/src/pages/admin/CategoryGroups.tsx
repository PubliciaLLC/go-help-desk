import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listGroups, addGroupScope, removeGroupScope, listGroupsForCategory, listGroupsForType } from '@/api/admin'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { TOUCH_SIZE } from '@/components/admin/touchTargets'
import { PlusIcon, XIcon, UsersRoundIcon } from 'lucide-react'
import type { Group } from '@/api/types'

// ── Groups subsection ─────────────────────────────────────────────────────────

export function GroupsSubsection({
  categoryId,
  typeId,
}: {
  categoryId: string
  typeId?: string
}) {
  const qc = useQueryClient()
  const [addingGroup, setAddingGroup] = useState(false)
  const [selectedGroupId, setSelectedGroupId] = useState('')

  const queryKey = typeId
    ? ['ctiGroups', categoryId, typeId]
    : ['ctiGroups', categoryId]

  const { data: assignedGroups = [] } = useQuery<Group[]>({
    queryKey,
    queryFn: () => typeId
      ? listGroupsForType(categoryId, typeId)
      : listGroupsForCategory(categoryId),
  })

  const { data: allGroups = [] } = useQuery<Group[]>({
    queryKey: ['admin', 'groups'],
    queryFn: listGroups,
    enabled: addingGroup,
  })

  const addMutation = useMutation({
    mutationFn: () => addGroupScope(selectedGroupId, { category_id: categoryId, type_id: typeId }),
    onSuccess: () => {
      setAddingGroup(false)
      setSelectedGroupId('')
      qc.invalidateQueries({ queryKey })
    },
  })

  const removeMutation = useMutation({
    mutationFn: (groupId: string) => removeGroupScope(groupId, { category_id: categoryId, type_id: typeId }),
    onSuccess: () => qc.invalidateQueries({ queryKey }),
  })
  const removeError = removeMutation.isError ? extractError(removeMutation.error) : ''

  const assignedIds = new Set(assignedGroups.map((g) => g.id))
  // An archived group is never offered for a new scope, but one already in scope
  // stays listed, labelled (S-4).
  const available = allGroups.filter((g) => g.active && !assignedIds.has(g.id))

  return (
    <div className="px-3 py-2 border-t border-border">
      <div className="flex items-center gap-1.5 mb-2">
        <UsersRoundIcon className="h-3 w-3 text-fg-faint" />
        <span className="text-xs font-semibold uppercase tracking-wide text-fg-faint">Groups</span>
      </div>
      {removeError && <p role="alert" className="mb-2 text-xs text-danger-fg">{removeError}</p>}
      {addMutation.isError && <p role="alert" className="mb-2 text-xs text-danger-fg wrap-anywhere">{extractError(addMutation.error)}</p>}
      <div className="flex flex-wrap gap-1.5">
        {assignedGroups.map((g) => (
          <span
            key={g.id}
            className="inline-flex max-w-full items-center gap-1 rounded-full bg-selected px-2.5 py-0.5 text-xs font-medium text-selected-fg"
          >
            <span className="min-w-0 wrap-anywhere">{g.active ? g.name : `${g.name} (archived)`}</span>
            <button
              onClick={() => removeMutation.mutate(g.id)}
              className={`shrink-0 text-link hover:text-selected-fg ${TOUCH_SIZE}`}
              title="Remove group"
            >
              <XIcon className="h-3 w-3" />
            </button>
          </span>
        ))}
        {addingGroup ? (
          <div className="flex items-center gap-1.5">
            <select
              autoFocus
              className="rounded border border-border-strong bg-background px-2 py-0.5 text-xs focus:outline-none focus:ring-1 focus:ring-ring"
              value={selectedGroupId}
              onChange={(e) => setSelectedGroupId(e.target.value)}
            >
              <option value="">Select group…</option>
              {available.map((g) => (
                <option key={g.id} value={g.id}>{g.name}</option>
              ))}
            </select>
            <Button
              size="sm"
              className="h-6 px-2 text-xs"
              onClick={() => addMutation.mutate()}
              disabled={!selectedGroupId || addMutation.isPending}
            >
              Add
            </Button>
            <Button
              size="sm"
              variant="ghost"
              className="h-6 px-2 text-xs"
              onClick={() => { setAddingGroup(false); setSelectedGroupId(''); addMutation.reset() }}
            >
              Cancel
            </Button>
          </div>
        ) : (
          <button
            onClick={() => setAddingGroup(true)}
            className="inline-flex items-center gap-1 rounded-full border border-dashed border-border-strong px-2.5 py-0.5 text-xs text-fg-faint hover:border-info-border hover:text-link"
          >
            <PlusIcon className="h-3 w-3" /> Add group
          </button>
        )}
      </div>
    </div>
  )
}
