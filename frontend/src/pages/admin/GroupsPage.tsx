import { useState } from 'react'
import { useQuery, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import {
  listGroups,
  createGroup,
  updateGroup,
  deleteGroup,
  listGroupMembers,
  addGroupMember,
  removeGroupMember,
} from '@/api/admin'
import { listAllUsers } from '@/api/admin'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Select } from '@/components/ui/select'
import { useCreateDisclosure } from '@/components/admin/useCreateDisclosure'
import { CreateStatus } from '@/components/admin/CreateStatus'
import { PlusIcon, Trash2Icon, UsersIcon, PencilIcon, XIcon, CheckIcon, ArchiveIcon, ArchiveRestoreIcon } from 'lucide-react'
import type { Group, User } from '@/api/types'

// GET /admin/groups is what the admin pages read; the ticket page and the list
// filters read the groups from another endpoint, under their own keys.
function refreshGroups(qc: QueryClient) {
  for (const queryKey of [['admin', 'groups'], ['groups-shared'], ['filter-groups']]) {
    qc.invalidateQueries({ queryKey })
  }
}

// ── Inline editable group name ────────────────────────────────────────────────

function GroupNameEditor({ group, onSaved }: { group: Group; onSaved: () => void }) {
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(group.name)
  const [desc, setDesc] = useState(group.description)
  const [error, setError] = useState('')
  const qc = useQueryClient()

  const mutation = useMutation({
    mutationFn: () => updateGroup(group.id, { name, description: desc }),
    onSuccess: () => {
      refreshGroups(qc)
      setEditing(false)
      setError('')
      onSaved()
    },
    onError: (err) => setError(extractError(err)),
  })

  if (!editing) {
    return (
      <div className="flex min-w-0 items-center gap-2">
        <div className="min-w-0 wrap-anywhere">
          <div className="font-medium text-fg">{group.name}</div>
          {group.description && <div className="text-xs text-fg-faint">{group.description}</div>}
        </div>
        <button
          onClick={() => setEditing(true)}
          className="shrink-0 text-fg-faint hover:text-fg-muted ml-1"
          title="Edit group"
        >
          <PencilIcon className="h-3.5 w-3.5" />
        </button>
      </div>
    )
  }

  return (
    <div className="min-w-0 space-y-1">
      <Input
        value={name}
        onChange={(e) => setName(e.target.value)}
        className="h-7 text-sm"
        autoFocus
      />
      <Input
        value={desc}
        onChange={(e) => setDesc(e.target.value)}
        className="h-7 text-xs"
        placeholder="Description (optional)"
      />
      {error && <p role="alert" className="text-xs text-danger-fg">{error}</p>}
      <div className="flex gap-1">
        <button
          onClick={() => mutation.mutate()}
          disabled={mutation.isPending}
          className="text-success-fg hover:text-success-fg-strong"
          title="Save"
        >
          <CheckIcon className="h-4 w-4" />
        </button>
        <button
          onClick={() => { setEditing(false); setName(group.name); setDesc(group.description) }}
          className="text-fg-faint hover:text-fg-muted"
          title="Cancel"
        >
          <XIcon className="h-4 w-4" />
        </button>
      </div>
    </div>
  )
}

// ── Members panel ─────────────────────────────────────────────────────────────

function MembersPanel({ group, allUsers }: { group: Group; allUsers: User[] }) {
  const [selectedUserId, setSelectedUserId] = useState('')
  const [error, setError] = useState('')
  const qc = useQueryClient()

  const membersQuery = useQuery({
    queryKey: ['group-members', group.id],
    queryFn: () => listGroupMembers(group.id),
  })
  const members = membersQuery.data ?? []

  const memberIds = new Set(members.map((m) => m.id))
  const eligible = allUsers.filter((u) => (u.role === 'staff' || u.role === 'admin') && !memberIds.has(u.id))

  const addMutation = useMutation({
    mutationFn: () => addGroupMember(group.id, selectedUserId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['group-members', group.id] })
      setSelectedUserId('')
      setError('')
    },
    onError: (err) => setError(extractError(err)),
  })

  const removeMutation = useMutation({
    mutationFn: (userId: string) => removeGroupMember(group.id, userId),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['group-members', group.id] }),
    onError: (err) => setError(extractError(err)),
  })

  return (
    <div className="space-y-3">
      <QueryError query={membersQuery} what="members" />
      {membersQuery.data === undefined ? null : members.length === 0 ? (
        <p className="text-xs text-fg-faint">No members yet.</p>
      ) : (
        <ul className="space-y-1">
          {members.map((m) => (
            <li key={m.id} className="flex items-center justify-between gap-2 text-sm">
              <span className="min-w-0 wrap-anywhere">
                {m.display_name}
                <span className="ml-1 text-xs text-fg-faint">{m.email}</span>
              </span>
              <button
                onClick={() => removeMutation.mutate(m.id)}
                disabled={removeMutation.isPending}
                className="shrink-0 text-fg-faint hover:text-danger-fg"
                title="Remove member"
              >
                <XIcon className="h-3.5 w-3.5" />
              </button>
            </li>
          ))}
        </ul>
      )}

      {membersQuery.data !== undefined && eligible.length > 0 && (
        <div className="flex gap-2">
          <Select
            className="h-8 min-w-0 text-xs flex-1"
            value={selectedUserId}
            onChange={(e) => setSelectedUserId(e.target.value)}
          >
            <option value="">Add a staff member…</option>
            {eligible.map((u) => (
              <option key={u.id} value={u.id}>
                {u.display_name} ({u.email})
              </option>
            ))}
          </Select>
          <Button
            size="sm"
            className="h-8 text-xs"
            onClick={() => addMutation.mutate()}
            disabled={!selectedUserId || addMutation.isPending}
          >
            Add
          </Button>
        </div>
      )}
      {error && <p role="alert" className="text-xs text-danger-fg">{error}</p>}
    </div>
  )
}

// ── Group row ─────────────────────────────────────────────────────────────────

// An archived group keeps its tickets and members; it is greyed and labelled.
// Archiving asks first (it changes what can be assigned); restoring does not.
function GroupRow({ group, allUsers, onArchive, onRestore, onDelete }: {
  group: Group
  allUsers: User[]
  onArchive: () => void
  onRestore: () => void
  onDelete: () => void
}) {
  const [expanded, setExpanded] = useState(false)

  return (
    <Card data-archived={!group.active} className={group.active ? '' : 'opacity-70'}>
      <CardHeader className="py-3 px-4">
        <div className="flex items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-2">
            <GroupNameEditor group={group} onSaved={() => {}} />
            {!group.active && <span className="rounded bg-muted-strong px-1.5 py-0.5 text-xs text-fg">Archived</span>}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button
              onClick={() => setExpanded((v) => !v)}
              className="flex items-center gap-1 text-xs text-link hover:text-info-fg-strong"
            >
              <UsersIcon className="h-3.5 w-3.5" />
              Members
            </button>
            {group.active ? (
              <button onClick={onArchive} className="text-fg-faint hover:text-warning-fg" title="Archive group">
                <ArchiveIcon className="h-4 w-4" />
              </button>
            ) : (
              <button onClick={onRestore} className="text-fg-faint hover:text-success-fg" title="Restore group">
                <ArchiveRestoreIcon className="h-4 w-4" />
              </button>
            )}
            <button
              onClick={onDelete}
              className="text-fg-faint hover:text-danger-fg"
              title="Delete group"
            >
              <Trash2Icon className="h-4 w-4" />
            </button>
          </div>
        </div>
      </CardHeader>
      {expanded && (
        <CardContent className="pt-0 px-4 pb-4">
          <MembersPanel group={group} allUsers={allUsers} />
        </CardContent>
      )}
    </Card>
  )
}

// ── Page ──────────────────────────────────────────────────────────────────────

export function GroupsPage() {
  const qc = useQueryClient()
  const [newName, setNewName] = useState('')
  const [newDesc, setNewDesc] = useState('')
  const [formError, setFormError] = useState('')
  const [pendingDelete, setPendingDelete] = useState<Group | null>(null)
  const [pendingArchive, setPendingArchive] = useState<Group | null>(null)

  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: listGroups,
  })
  const groups = groupsQuery.data ?? []

  // Only staff and administrators can be members, and the picker has to offer
  // every one of them: GET /admin/users is paged, so this reads all its pages
  // (for these two roles, not for every account).
  const { data: allUsers = [] } = useQuery({
    queryKey: ['users', 'group-members-picker'],
    queryFn: async () => [
      ...(await listAllUsers({ role: 'staff' })),
      ...(await listAllUsers({ role: 'admin' })),
    ],
  })

  const createMutation = useMutation({
    mutationFn: () => createGroup({ name: newName.trim(), description: newDesc.trim() }),
    onSuccess: () => {
      refreshGroups(qc)
      setNewName('')
      setNewDesc('')
      setFormError('')
      create.done('Group created')
    },
    onError: (err) => setFormError(extractError(err)),
  })

  const create = useCreateDisclosure({
    addLabel: 'Add new group',
    discard: () => {
      setNewName('')
      setNewDesc('')
      setFormError('')
    },
    isDirty: () => newName !== '' || newDesc !== '',
    busy: createMutation.isPending,
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteGroup(id),
    onSuccess: () => {
      refreshGroups(qc)
      setPendingDelete(null)
    },
  })

  const activeMutation = useMutation({
    mutationFn: ({ id, active }: { id: string; active: boolean }) => updateGroup(id, { active }),
    onSuccess: () => {
      refreshGroups(qc)
      setPendingArchive(null)
    },
  })

  // A group a ticket holds is refused (409 group_in_use): the dialog then offers
  // to archive it instead, which is the way out the server points to.
  const inUse = deleteMutation.isError && extractErrorCode(deleteMutation.error) === 'group_in_use'

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h1 className="text-2xl font-bold text-fg">Groups</h1>
          <Button id={create.triggerId} className="shrink-0 pointer-coarse:min-h-11" {...create.buttonProps}>
            {!create.open && <PlusIcon className="mr-2 h-4 w-4" />}
            {create.label}
          </Button>
        </div>
        <CreateStatus message={create.status} />

        <p className="text-sm text-fg-faint">
          Groups are named pools of staff members. Tickets can be assigned to a group; any member
          can view and act on those tickets. A group that tickets hold is archived rather than deleted.
        </p>

        {create.open && (
        <Card {...create.panelProps}>
          <CardHeader>
            <CardTitle className="text-sm">New group</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="flex flex-col gap-3 sm:flex-row">
              <div className="min-w-0 flex-1 space-y-1">
                <Label htmlFor="new-group-name" className="text-xs">Name</Label>
                <Input
                  id="new-group-name"
                  placeholder="e.g. Tier 1 Support"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                />
              </div>
              <div className="min-w-0 flex-1 space-y-1">
                <Label htmlFor="new-group-description" className="text-xs">Description (optional)</Label>
                <Input
                  id="new-group-description"
                  placeholder="e.g. First-line help desk staff"
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                />
              </div>
            </div>
            {formError && <p role="alert" className="text-sm text-danger-fg">{formError}</p>}
            <div className="flex gap-2">
              <Button
                className="pointer-coarse:min-h-11"
                onClick={() => createMutation.mutate()}
                disabled={!newName.trim() || createMutation.isPending}
                size="sm"
              >
                <PlusIcon className="mr-2 h-4 w-4" />
                {createMutation.isPending ? 'Creating…' : 'Create group'}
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

        {activeMutation.isError && !pendingArchive && (
          <p role="alert" className="text-sm text-danger-fg">{extractError(activeMutation.error)}</p>
        )}

        {/* Group list */}
        <QueryError query={groupsQuery} what="groups" />
        {groupsQuery.isLoading ? (
          <p className="text-sm text-fg-faint">Loading…</p>
        ) : groupsQuery.data === undefined ? null : groups.length === 0 ? (
          <div className="rounded-lg border bg-card px-4 py-8 text-center">
            <p className="text-sm text-fg-faint">
              No groups yet. A group is a pool of staff that tickets can be assigned to.
            </p>
            {!create.open && (
              <Button className="mt-3 pointer-coarse:min-h-11" {...create.buttonProps}>
                <PlusIcon className="mr-2 h-4 w-4" />
                Add new group
              </Button>
            )}
          </div>
        ) : (
          <div className="space-y-3">
            {groups.map((g) => (
              <GroupRow
                key={g.id}
                group={g}
                allUsers={allUsers}
                onArchive={() => setPendingArchive(g)}
                onRestore={() => activeMutation.mutate({ id: g.id, active: true })}
                onDelete={() => setPendingDelete(g)}
              />
            ))}
          </div>
        )}
      </div>
      <ConfirmDialog {...create.discardProps} />

      <ConfirmDialog
        open={pendingArchive !== null}
        onOpenChange={(open) => { if (!open) { setPendingArchive(null); activeMutation.reset() } }}
        error={activeMutation.isError ? extractError(activeMutation.error) : undefined}
        title={`Archive group "${pendingArchive?.name ?? ''}"?`}
        description="It can no longer be given new tickets, and new tickets are no longer routed to it. Tickets it already has keep it, including open ones; its members can still see and work them. You can restore it at any time."
        confirmLabel="Archive group"
        destructive={false}
        isPending={activeMutation.isPending}
        onConfirm={() => { if (pendingArchive) activeMutation.mutate({ id: pendingArchive.id, active: false }) }}
      />
      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => { if (!open) { setPendingDelete(null); deleteMutation.reset() } }}
        error={deleteMutation.isError ? extractError(deleteMutation.error) : undefined}
        title={`Delete group "${pendingDelete?.name ?? ''}"?`}
        description={inUse
          ? 'Tickets hold this group, so it cannot be deleted. Archive it instead: its tickets keep it, and it is no longer offered for new ones.'
          : 'Only a group that no ticket holds can be deleted. Its members and category links go with it.'}
        confirmLabel={inUse ? 'Archive instead' : 'Delete group'}
        destructive={!inUse}
        isPending={deleteMutation.isPending}
        onConfirm={() => {
          if (!pendingDelete) return
          if (inUse) {
            // Archive instead: hand over to the archive dialog for this group.
            setPendingArchive(pendingDelete)
            setPendingDelete(null)
            deleteMutation.reset()
            return
          }
          deleteMutation.mutate(pendingDelete.id)
        }}
      />
    </Layout>
  )
}
