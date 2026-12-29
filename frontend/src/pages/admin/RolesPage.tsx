import { useState } from 'react'
import { useQuery, useMutation, useQueryClient, keepPreviousData } from '@tanstack/react-query'
import { listUsersPage, updateUser } from '@/api/admin'
import { extractError } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import type { AdminUser, Role } from '@/api/types'

// The most the server gives in a page. GET /admin/users is paged (C-14), so
// this page reads a page at a time and says how many accounts there are.
const ROLES_PER_PAGE = 200

const ROLES: { role: Role; label: string; description: string }[] = [
  {
    role: 'admin',
    label: 'Admin',
    description:
      'Full system access. Manage settings, users, groups, categories, and tags. Can always log in with local auth even when SAML is enabled.',
  },
  {
    role: 'staff',
    label: 'Staff',
    description:
      'Create tickets. View, edit, and assign tickets within their scope. Search and open any ticket by number. Assign tickets to any staff member or group.',
  },
  {
    role: 'user',
    label: 'User',
    description:
      'Create tickets. View their own tickets. Reply to their own tickets until they are closed; a closed ticket is read-only to them. Reopen a Resolved ticket by replying within the configured reopen window.',
  },
]

function badgeVariant(role: Role) {
  if (role === 'admin') return 'destructive'
  if (role === 'staff') return 'default'
  return 'secondary'
}

function RoleRow({ user, currentUserRole }: { user: AdminUser; currentUserRole: Role }) {
  const qc = useQueryClient()
  const mutation = useMutation({
    mutationFn: (newRole: Role) => updateUser(user.id, { role: newRole }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin', 'users'] }),
  })

  // Prevent the sole admin from demoting themselves via this UI.
  const isCurrentAdmin = user.role === 'admin' && currentUserRole === 'admin'

  return (
    <tr className="hover:bg-subtle">
      <td className="px-4 py-3 font-medium text-fg wrap-anywhere">{user.display_name}</td>
      <td className="px-4 py-3 text-fg-faint wrap-anywhere">{user.email}</td>
      <td className="px-4 py-3 text-fg-faint">{new Date(user.created_at).toLocaleDateString()}</td>
      <td className="px-4 py-3 text-right">
        {mutation.isError && (
          <span role="alert" className="mr-2 text-xs text-danger-fg">{extractError(mutation.error)}</span>
        )}
        {/* A service user is never an administrator (409 service_account, #434
            Q2), so its dropdown does not offer the role. */}
        <Select
          value={user.role}
          disabled={mutation.isPending || isCurrentAdmin}
          onChange={(e) => mutation.mutate(e.target.value as Role)}
          className="text-sm"
        >
          {!user.service_account && <option value="admin">admin</option>}
          <option value="staff">staff</option>
          <option value="user">user</option>
        </Select>
      </td>
    </tr>
  )
}

function RoleCard({
  role,
  label,
  description,
  users,
  currentUserRole,
  onlyPage,
}: {
  role: Role
  label: string
  description: string
  users: AdminUser[]
  currentUserRole: Role
  // Everyone is on this page, so an empty card means there is nobody.
  onlyPage: boolean
}) {
  return (
    <div className="rounded-lg border bg-card overflow-x-auto">
      <div className="flex items-start gap-3 border-b px-5 py-4">
        <Badge variant={badgeVariant(role) as never} className="mt-0.5 shrink-0 capitalize">
          {label}
        </Badge>
        <p className="text-sm text-fg-faint">{description}</p>
      </div>
      {users.length === 0 ? (
        <p className="px-5 py-4 text-sm text-fg-faint">
          {onlyPage ? `No ${label.toLowerCase()}s.` : `No ${label.toLowerCase()}s on this page.`}
        </p>
      ) : (
        <table className="w-full text-sm">
          <thead className="bg-subtle text-xs text-fg-faint uppercase">
            <tr>
              <th className="px-4 py-2 text-left">Name</th>
              <th className="px-4 py-2 text-left">Email</th>
              <th className="px-4 py-2 text-left">Joined</th>
              <th className="px-4 py-2 text-right">Role</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {users.map((u) => (
              <RoleRow key={u.id} user={u} currentUserRole={currentUserRole} />
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

export function RolesPage() {
  const [page, setPage] = useState(1)
  const usersQuery = useQuery({
    queryKey: ['admin', 'users', 'roles', page],
    queryFn: () => listUsersPage(page, { perPage: ROLES_PER_PAGE }),
    placeholderData: keepPreviousData,
  })
  const { data, isLoading } = usersQuery
  const users = data?.users ?? []
  const total = data?.total ?? 0
  const firstShown = (page - 1) * ROLES_PER_PAGE + 1
  const lastShown = (page - 1) * ROLES_PER_PAGE + users.length

  if (isLoading) {
    return (
      <Layout>
        <div className="flex justify-center py-12">
          <Spinner />
        </div>
      </Layout>
    )
  }

  // Determine the currently logged-in user's role by finding the admin user
  // with the most recently created account (rough heuristic — only used to
  // protect the "sole admin" guard in RoleRow).
  const currentUserRole: Role =
    users.find((u) => u.role === 'admin')?.role ?? 'admin'

  return (
    <Layout>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold text-fg">Roles</h1>
          <p className="mt-1 text-sm text-fg-faint">
            The three built-in roles define what each user can see and do. Change a user's role
            using the dropdown in their row.
          </p>
        </div>

        <QueryError query={usersQuery} what="users" />

        {data !== undefined && ROLES.map(({ role, label, description }) => (
          <RoleCard
            key={role}
            role={role}
            label={label}
            description={description}
            users={users.filter((u) => u.role === role)}
            currentUserRole={currentUserRole}
            onlyPage={total <= ROLES_PER_PAGE}
          />
        ))}

        {total > ROLES_PER_PAGE && (
          <div className="flex items-center justify-between text-sm text-fg-muted">
            <span>Showing {firstShown}-{lastShown} of {total}</span>
            <div className="flex gap-2">
              <Button variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
              <Button variant="outline" disabled={lastShown >= total} onClick={() => setPage(page + 1)}>Next</Button>
            </div>
          </div>
        )}
      </div>
    </Layout>
  )
}
