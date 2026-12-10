import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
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
import { extractError } from '@/api/client'
import { Layout } from '@/components/Layout'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Select } from '@/components/ui/select'
import { PlusIcon, Trash2Icon, UsersIcon, PencilIcon, XIcon, CheckIcon } from 'lucide-react'
import type { Group, User } from '@/api/types'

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
      qc.invalidateQueries({ queryKey: ['groups'] })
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

  const { data: members = [] } = useQuery({
    queryKey: ['group-members', group.id],
    queryFn: () => listGroupMembers(group.id),
  })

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
      {members.length === 0 ? (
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

      {eligible.length > 0 && (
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

function GroupRow({ group, allUsers, onDelete }: { group: Group; allUsers: User[]; onDelete: () => void }) {
  const [expanded, setExpanded] = useState(false)

  return (
    <Card>
      <CardHeader className="py-3 px-4">
        <div className="flex items-center justify-between gap-3">
          <GroupNameEditor group={group} onSaved={() => {}} />
          <div className="flex items-center gap-2 shrink-0">
            <button
              onClick={() => setExpanded((v) => !v)}
              className="flex items-center gap-1 text-xs text-link hover:text-info-fg-strong"
            >
              <UsersIcon className="h-3.5 w-3.5" />
              Members
            </button>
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

  const { data: groups = [], isLoading } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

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
      qc.invalidateQueries({ queryKey: ['groups'] })
      setNewName('')
      setNewDesc('')
      setFormError('')
    },
    onError: (err) => setFormError(extractError(err)),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteGroup(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['groups'] })
      setPendingDelete(null)
    },
  })

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex items-center justify-between">
          <h1 className="text-2xl font-bold text-fg">Groups</h1>
        </div>

        <p className="text-sm text-fg-faint">
          Groups are named pools of staff members. Tickets can be assigned to a group; any member
          can view and act on those tickets.
        </p>

        {/* Create form */}
        <Card>
          <CardHeader>
            <CardTitle className="text-sm">New group</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="flex flex-col gap-3 sm:flex-row">
              <div className="min-w-0 flex-1 space-y-1">
                <Label className="text-xs">Name</Label>
                <Input
                  placeholder="e.g. Tier 1 Support"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                />
              </div>
              <div className="min-w-0 flex-1 space-y-1">
                <Label className="text-xs">Description (optional)</Label>
                <Input
                  placeholder="e.g. First-line help desk staff"
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                />
              </div>
            </div>
            {formError && <p role="alert" className="text-sm text-danger-fg">{formError}</p>}
            <Button
              onClick={() => createMutation.mutate()}
              disabled={!newName.trim() || createMutation.isPending}
              size="sm"
            >
              <PlusIcon className="mr-2 h-4 w-4" />
              {createMutation.isPending ? 'Creating…' : 'Create group'}
            </Button>
          </CardContent>
        </Card>

        {/* Group list */}
        {isLoading ? (
          <p className="text-sm text-fg-faint">Loading…</p>
        ) : groups.length === 0 ? (
          <p className="text-sm text-fg-faint">No groups yet.</p>
        ) : (
          <div className="space-y-3">
            {groups.map((g) => (
              <GroupRow
                key={g.id}
                group={g}
                allUsers={allUsers}
                onDelete={() => setPendingDelete(g)}
              />
            ))}
          </div>
        )}
      </div>
      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => { if (!open) { setPendingDelete(null); deleteMutation.reset() } }}
        error={deleteMutation.isError ? extractError(deleteMutation.error) : undefined}
        title={`Delete group "${pendingDelete?.name ?? ''}"?`}
        description="Members will be unassigned and tickets currently routed to this group will need to be reassigned."
        confirmLabel="Delete group"
        isPending={deleteMutation.isPending}
        onConfirm={() => { if (pendingDelete) deleteMutation.mutate(pendingDelete.id) }}
      />
    </Layout>
  )
}
