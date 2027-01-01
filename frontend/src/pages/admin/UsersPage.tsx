import { useState } from 'react'
import { authTypeLabel } from '@/lib/authType'
import { useQuery, useMutation, useQueryClient, keepPreviousData } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { listUsersPage, createUser, USERS_PER_PAGE } from '@/api/admin'
import { extractError } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import { Badge } from '@/components/ui/badge'
import { Spinner } from '@/components/ui/spinner'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { PlusIcon, SearchIcon, UploadIcon } from 'lucide-react'
import type { Role } from '@/api/types'

const ROLES: Role[] = ['admin', 'staff', 'user']

type Show = 'all' | 'people' | 'service'

// "Show disabled users" (#877) is off on a first visit and kept for the tab, so
// it survives a trip into a user and back. The page keeps its other filters in
// component state only, so this one is not in the address either.
const SHOW_DISABLED_KEY = 'ghd.users.show-disabled'

function readShowDisabled(): boolean {
  try {
    return sessionStorage.getItem(SHOW_DISABLED_KEY) === '1'
  } catch {
    return false
  }
}

function storeShowDisabled(on: boolean) {
  try {
    if (on) sessionStorage.setItem(SHOW_DISABLED_KEY, '1')
    else sessionStorage.removeItem(SHOW_DISABLED_KEY)
  } catch {
    // Storage blocked: the switch simply starts off next time.
  }
}

function roleBadge(role: Role) {
  if (role === 'admin') return 'destructive'
  if (role === 'staff') return 'default'
  return 'secondary'
}

export function UsersPage() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [showCreate, setShowCreate] = useState(false)
  const [email, setEmail] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [role, setRole] = useState<Role>('user')
  const [password, setPassword] = useState('')
  const [formError, setFormError] = useState('')
  const [show, setShow] = useState<Show>('all')

  // The box is a draft until submitted, so each keystroke is not a request.
  const [searchDraft, setSearchDraft] = useState('')
  const [search, setSearch] = useState('')
  const [roleFilter, setRoleFilter] = useState<Role | ''>('')
  const [page, setPage] = useState(1)
  const [showDisabled, setShowDisabled] = useState(readShowDisabled)

  const serviceAccount = show === 'all' ? undefined : show === 'service'
  const usersQuery = useQuery({
    queryKey: ['admin', 'users', { page, search, roleFilter, show, showDisabled }],
    queryFn: () => listUsersPage(page, {
      q: search,
      role: roleFilter,
      serviceAccount,
      // Off sends disabled=false (enabled accounts only); on sends nothing.
      disabled: showDisabled ? undefined : false,
    }),
    // Keep the old rows on screen while the next page loads rather than
    // flashing a spinner between every click.
    placeholderData: keepPreviousData,
  })
  const { data, isLoading, isPlaceholderData } = usersQuery
  const users = data?.users ?? []
  const total = data?.total ?? 0
  const firstShown = (page - 1) * USERS_PER_PAGE + 1
  const lastShown = (page - 1) * USERS_PER_PAGE + users.length

  // An empty answer to a search or role filter may be only the disabled
  // accounts it matches. One cheap count, with the same filters and disabled
  // accounts only, says so, and only when that is the case that needs saying.
  const searching = search !== '' || roleFilter !== '' || show !== 'all'
  const hintWanted = data !== undefined && !showDisabled && searching && users.length === 0 && !isLoading && !isPlaceholderData
  const { data: hidden } = useQuery({
    queryKey: ['admin', 'users', 'disabled-hint', { search, roleFilter, show }],
    queryFn: () => listUsersPage(1, { q: search, role: roleFilter, serviceAccount, disabled: true, perPage: 1 }),
    enabled: hintWanted,
  })
  const hiddenCount = hintWanted ? (hidden?.total ?? 0) : 0
  const hint = hiddenCount === 0
    ? null
    : `${hiddenCount === 1 ? '1 disabled account matches' : `${hiddenCount} disabled accounts match`}. Turn on Show disabled users.`

  const createMutation = useMutation({
    mutationFn: () => createUser({ email, display_name: displayName, role, password }),
    onSuccess: () => {
      setShowCreate(false)
      setEmail('')
      setDisplayName('')
      setRole('user')
      setPassword('')
      setFormError('')
      qc.invalidateQueries({ queryKey: ['admin', 'users'] })
    },
    onError: (err) => setFormError(extractError(err)),
  })

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-2xl font-bold text-fg">Users</h1>
            <p className="mt-1 text-sm text-fg-faint">Click a user to edit their profile, groups, and account settings.</p>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Select
              aria-label="Show"
              value={show}
              onChange={(e) => {
                setShow(e.target.value as Show)
                setPage(1)
              }}
              className="w-44"
            >
              <option value="all">All accounts</option>
              <option value="people">People</option>
              <option value="service">Service accounts</option>
            </Select>
            <Button variant="outline" onClick={() => navigate({ to: '/admin/users/import' })}>
              <UploadIcon className="mr-2 h-4 w-4" />
              Import users
            </Button>
            <Button onClick={() => setShowCreate(!showCreate)}>
              <PlusIcon className="mr-2 h-4 w-4" />
              Add User
            </Button>
          </div>
        </div>

        {showCreate && (
          <Card>
            <CardHeader>
              <CardTitle className="text-base">New user</CardTitle>
            </CardHeader>
            <CardContent>
              <div className="grid grid-cols-2 gap-4">
                <div className="space-y-1">
                  <Label htmlFor="new-user-email">Email</Label>
                  <Input
                    id="new-user-email"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    type="email"
                    autoComplete="off"
                    data-1p-ignore
                    data-lpignore="true"
                    data-bwignore="true"
                    data-form-type="other"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="new-user-display-name">Display name</Label>
                  <Input id="new-user-display-name" value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="new-user-role">Role</Label>
                  <Select id="new-user-role" value={role} onChange={(e) => setRole(e.target.value as Role)}>
                    {ROLES.map((r) => <option key={r} value={r}>{r}</option>)}
                  </Select>
                </div>
                <div className="space-y-1">
                  <Label htmlFor="new-user-password">Password</Label>
                  <Input
                    id="new-user-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    type="password"
                    autoComplete="new-password"
                    data-1p-ignore
                    data-lpignore="true"
                    data-bwignore="true"
                    data-form-type="other"
                  />
                </div>
              </div>
              {formError && <p role="alert" className="mt-2 text-sm text-danger-fg">{formError}</p>}
              <div className="mt-4 flex gap-2">
                <Button onClick={() => createMutation.mutate()} disabled={createMutation.isPending}>
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
                <Button variant="outline" onClick={() => setShowCreate(false)}>Cancel</Button>
              </div>
            </CardContent>
          </Card>
        )}

        <form
          role="search"
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            setSearch(searchDraft.trim())
            setPage(1)
          }}
        >
          <Input
            type="search"
            aria-label="Search users"
            placeholder="Search name or email"
            value={searchDraft}
            onChange={(e) => setSearchDraft(e.target.value)}
            className="max-w-xs"
          />
          <Button type="submit" variant="outline">
            <SearchIcon className="mr-2 h-4 w-4" />
            Search
          </Button>
          <Select
            aria-label="Filter by role"
            value={roleFilter}
            onChange={(e) => {
              setRoleFilter(e.target.value as Role | '')
              setPage(1)
            }}
            className="w-40"
          >
            <option value="">All roles</option>
            {ROLES.map((r) => <option key={r} value={r}>{r}</option>)}
          </Select>
          <label className="flex min-h-10 cursor-pointer items-center gap-2 text-sm text-fg-soft pointer-coarse:min-h-11">
            <input
              type="checkbox"
              className="h-4 w-4 shrink-0 rounded border-border-strong"
              checked={showDisabled}
              onChange={(e) => {
                setShowDisabled(e.target.checked)
                storeShowDisabled(e.target.checked)
                setPage(1)
              }}
            />
            Show disabled users
          </label>
        </form>

        <QueryError query={usersQuery} what="users" />
        {usersQuery.isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : usersQuery.data !== undefined && (
          <div className="rounded-lg border bg-card overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="bg-subtle text-xs text-fg-faint uppercase">
                <tr>
                  <th className="px-4 py-3 text-left">Name</th>
                  <th className="px-4 py-3 text-left">Email</th>
                  <th className="px-4 py-3 text-left">Role</th>
                  <th className="px-4 py-3 text-left">Login</th>
                  <th className="px-4 py-3 text-left">Joined</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {users.map((u) => (
                  <tr
                    key={u.id}
                    className="cursor-pointer hover:bg-selected transition-colors"
                    onClick={() => navigate({ to: '/admin/users/$id', params: { id: u.id } })}
                  >
                    <td className="px-4 py-3">
                      <span className={`font-medium wrap-anywhere ${u.disabled ? 'text-fg-muted' : 'text-fg'}`}>{u.display_name}</span>
                      {u.service_account && (
                        <Badge variant="secondary" className="ml-2 text-[10px]">Service</Badge>
                      )}
                      {u.disabled && (
                        <Badge variant="secondary" className="ml-2 text-[10px]">Disabled</Badge>
                      )}
                      {u.domain_exempt && (
                        <Badge variant="secondary" className="ml-2 text-[10px]">Domain exempt</Badge>
                      )}
                    </td>
                    <td className="px-4 py-3 text-fg-muted wrap-anywhere">{u.email}</td>
                    <td className="px-4 py-3">
                      <Badge variant={roleBadge(u.role) as never}>{u.role}</Badge>
                    </td>
                    <td className="px-4 py-3 text-fg-faint text-xs">
                      {authTypeLabel(u.auth_type)}
                    </td>
                    <td className="px-4 py-3 text-fg-faint">{new Date(u.created_at).toLocaleDateString()}</td>
                  </tr>
                ))}
                {users.length === 0 && (
                  <tr><td colSpan={5} className="px-4 py-8 text-center text-fg-faint">No users found.</td></tr>
                )}
              </tbody>
            </table>
          </div>
        )}

        {/* Always mounted, so a screen reader is told when the hint text arrives. */}
        <p role="status" aria-live="polite" className="text-center text-sm text-fg-muted empty:hidden">{hint}</p>

        {total > 0 && (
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
