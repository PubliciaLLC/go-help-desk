import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listUsersPage } from '@/api/admin'
import { Input } from '@/components/ui/input'
import { useAuthStore } from '@/store/auth'
import type { AdminUser } from '@/api/types'

const MIN_QUERY = 2
const PAUSE_MS = 250
const ADMINS_SHOWN = 10

// Why a listed account cannot own a key issued from here, or null when it can.
// Only staff are choosable. Administrators are listed greyed, so the person
// typing sees why they are not offered. Requesters and service accounts are
// never listed: the server refuses them as owners. The server enforces the same
// rules (DESIGN: "An administrator can issue a key for a staff member, or for
// themselves").
function reasonIneligible(u: AdminUser, selfId: string | undefined): string | null {
  if (selfId && u.id === selfId) return 'This is you: leave the box empty for your own key'
  if (u.role === 'admin') return 'Administrator: a key can be issued only for a staff member or yourself'
  if (u.disabled) return 'Disabled'
  return null
}

// Only staff and administrators are ever shown, whatever the server answered.
function listable(u: AdminUser): boolean {
  return !u.service_account && (u.role === 'staff' || u.role === 'admin')
}

// Pick the account a key is issued for (#450). Searched rather than listed: a
// help desk can have thousands of requesters, and the user list is paged.
// Two searches run for the text: staff (choosable) and administrators (greyed,
// with the reason, #868). Each is one page; a cut page says how many there are.
export function OwnerPicker({
  value,
  onChange,
  disabled,
}: {
  value: AdminUser | null
  onChange: (u: AdminUser | null) => void
  disabled?: boolean
}) {
  const uid = useId()
  const listId = `${uid}-owners`
  const selfId = useAuthStore((s) => s.user?.id)
  const inputRef = useRef<HTMLInputElement>(null)
  const changeRef = useRef<HTMLButtonElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState<number | null>(null)
  // Where focus goes once the value changes: to Change after a choice, to the
  // box after Change (its button and the box are different elements).
  const focusNext = useRef<'change' | 'input' | null>(null)

  // Waits for a pause in typing so each keystroke is not a request.
  useEffect(() => {
    const t = setTimeout(() => setQ(text.trim()), PAUSE_MS)
    return () => clearTimeout(t)
  }, [text])

  useEffect(() => {
    if (focusNext.current === 'change') changeRef.current?.focus()
    if (focusNext.current === 'input') inputRef.current?.focus()
    focusNext.current = null
  }, [value])

  // Keeps the active row on screen as the arrows move it.
  useEffect(() => {
    listRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' })
  }, [active])

  // Not refetched on window focus: a refetch would announce Searching again.
  const enabled = q.length >= MIN_QUERY && value === null
  const staffQ = useQuery({
    queryKey: ['admin', 'users', 'issue-for', 'staff', q],
    queryFn: () => listUsersPage(1, { q, role: 'staff', serviceAccount: false }),
    enabled,
    refetchOnWindowFocus: false,
  })
  const adminQ = useQuery({
    queryKey: ['admin', 'users', 'issue-for', 'admin', q],
    queryFn: () => listUsersPage(1, { q, role: 'admin', serviceAccount: false, perPage: ADMINS_SHOWN }),
    enabled,
    refetchOnWindowFocus: false,
  })

  if (value) {
    return (
      <div className="text-sm text-fg-soft">
        <span className="font-medium">Issue for</span>{' '}
        {value.display_name} ({value.email}, {value.role}){' '}
        <button
          ref={changeRef}
          type="button"
          className="text-xs text-link hover:underline"
          onClick={() => { focusNext.current = 'input'; onChange(null); setText('') }}
        >
          Change
        </button>
      </div>
    )
  }

  const typed = text.trim()
  const long = typed.length >= MIN_QUERY
  const debouncing = typed !== q
  // A paused query (offline) is pending, not an answer: it is not "nothing matches".
  const busy = staffQ.isFetching || adminQ.isFetching || staffQ.isPending || adminQ.isPending
  const searching = open && long && (debouncing || busy)
  const settled = open && long && !debouncing && !busy

  // A failed search with an answer cached keeps that answer; the error is then
  // not news, so it is not shown alongside the rows.
  const staffFailed = staffQ.isError && !staffQ.data
  const adminFailed = adminQ.isError && !adminQ.data
  const staffRows = (staffQ.data?.users ?? []).filter(listable)
  const staffIds = new Set(staffRows.map((u) => u.id))
  const adminRows = (adminQ.data?.users ?? []).filter((u) => listable(u) && !staffIds.has(u.id))
  const shown = settled
    ? [
        ...staffRows.filter((u) => reasonIneligible(u, selfId) === null),
        ...staffRows.filter((u) => reasonIneligible(u, selfId) !== null),
        ...adminRows,
      ]
    : []
  const choosable = shown.filter((u) => reasonIneligible(u, selfId) === null)
  const activeIdx = active !== null && active >= 0 && active < choosable.length ? active : null
  const activeRow = activeIdx === null ? null : shown.indexOf(choosable[activeIdx])
  const listOpen = shown.length > 0
  const optionId = (i: number) => `${listId}-${i}`

  // A group that was cut says so, and names its kind: staff, or administrators.
  const staffCut = settled && staffQ.data && staffQ.data.total > staffQ.data.users.length
    ? { n: staffQ.data.users.length, m: staffQ.data.total }
    : null
  const adminCut = settled && adminQ.data && adminQ.data.total > adminQ.data.users.length
    ? { n: adminQ.data.users.length, m: adminQ.data.total }
    : null
  const anyCut = staffCut !== null || adminCut !== null

  function choose(u: AdminUser) {
    focusNext.current = 'change'
    setText('')
    setActive(null)
    setOpen(false)
    onChange(u)
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    // An IME composition uses the arrows and Enter for its own candidates.
    if (e.nativeEvent.isComposing) return
    const n = choosable.length
    switch (e.key) {
      case 'Escape':
        // One press does something visible: close the list if it is showing, else clear the text.
        if (listOpen || searching) {
          e.preventDefault()
          setOpen(false)
          setActive(null)
        } else if (text !== '') {
          e.preventDefault()
          setText('')
        }
        return
      case 'ArrowDown':
        e.preventDefault()
        if (!open) {
          if (long) setOpen(true)
          return
        }
        if (n > 0) setActive(activeIdx === null ? 0 : Math.min(activeIdx + 1, n - 1))
        return
      case 'ArrowUp':
        e.preventDefault()
        if (!open) {
          if (long) setOpen(true)
          return
        }
        if (n > 0) setActive(activeIdx === null ? n - 1 : Math.max(activeIdx - 1, 0))
        return
      case 'Home':
      case 'End':
        // Only with a row already active, and without a modifier: otherwise the caret keeps the key.
        if (e.shiftKey || e.ctrlKey || e.metaKey || e.altKey) return
        if (!listOpen || activeIdx === null) return
        e.preventDefault()
        setActive(e.key === 'Home' ? 0 : n - 1)
        return
      case 'Enter':
        if (listOpen && activeIdx !== null) { e.preventDefault(); choose(choosable[activeIdx]) }
        return
    }
  }

  const more = anyCut ? ', more not shown' : ''
  const liveText = !open || !long || !settled
    ? (searching ? 'Searching' : '')
    : staffFailed
      ? 'Search failed'
      : shown.length === 0
        ? 'No matches'
        : staffRows.length === 0
          ? `No staff account matches. ${adminRows.length} ${adminRows.length === 1 ? 'administrator' : 'administrators'} listed, none can be chosen.${more}`
          : anyCut
            ? `${shown.length} shown, more not shown`
            : `${shown.length} ${shown.length === 1 ? 'match' : 'matches'}`

  return (
    <div
      className="space-y-1"
      // Click outside, or Tab away, leaves the box: the list closes and the text stays.
      onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOpen(false) }}
    >
      <label className="block text-sm text-fg-soft">
        <span className="font-medium">Issue for</span>
        <span className="ml-2 text-xs text-fg-faint">optional — search by name or email; leave empty to make a key for yourself</span>
        <Input
          ref={inputRef}
          role="combobox"
          aria-expanded={listOpen}
          aria-controls={listOpen ? listId : undefined}
          aria-autocomplete="list"
          aria-activedescendant={activeRow === null ? undefined : optionId(activeRow)}
          autoComplete="off"
          value={text}
          onChange={(e) => { setText(e.target.value); setOpen(true); setActive(null) }}
          onFocus={() => setOpen(true)}
          onKeyDown={onKeyDown}
          disabled={disabled}
          className="mt-1 max-w-xs"
        />
      </label>

      {searching && <p className="text-sm text-fg-faint">Searching...</p>}
      {settled && staffFailed && (
        <p className="text-sm text-danger-fg">Search failed. Type again to retry.</p>
      )}
      {settled && !staffFailed && staffRows.length === 0 && (
        <div className="max-w-xs text-sm text-fg-faint">
          <p>No staff account matches &quot;{q}&quot;.</p>
          <p className="text-xs">{NOBODY_REASON}</p>
        </div>
      )}
      {settled && adminFailed && (
        <p className="text-xs text-fg-faint">Administrators could not be searched.</p>
      )}

      {listOpen && (
        <ul
          ref={listRef}
          id={listId}
          role="listbox"
          aria-label="Matching accounts"
          // Keeps focus in the box while a row is pressed, so the blur above does not close the list first.
          onMouseDown={(e) => e.preventDefault()}
          className="max-h-72 max-w-xs overflow-y-auto divide-y rounded border bg-card text-sm"
        >
          {shown.map((u, i) => {
            const why = reasonIneligible(u, selfId)
            const ci = why === null ? choosable.indexOf(u) : -1
            const isActive = ci !== -1 && ci === activeIdx
            return (
              <li
                key={u.id}
                id={optionId(i)}
                role="option"
                aria-selected={isActive}
                aria-disabled={why === null ? undefined : true}
                onClick={() => { if (why === null) choose(u) }}
                className={
                  why === null
                    ? `cursor-pointer px-3 py-1.5 hover:bg-subtle pointer-coarse:flex pointer-coarse:min-h-11 pointer-coarse:flex-col pointer-coarse:justify-center${isActive ? ' bg-subtle' : ''}`
                    : 'cursor-not-allowed px-3 py-1.5 text-fg-faint opacity-60 pointer-coarse:flex pointer-coarse:min-h-11 pointer-coarse:flex-col pointer-coarse:justify-center'
                }
              >
                <span className={why === null ? 'text-fg' : undefined}>{u.display_name}</span>{' '}
                <span className="text-xs text-fg-faint">{u.email} · {u.role}</span>
                {why !== null && <span className="block text-xs text-fg-soft">{why}</span>}
              </li>
            )
          })}
        </ul>
      )}
      {staffCut && (
        <p className="text-xs text-fg-faint">Showing the first {staffCut.n} of {staffCut.m} staff accounts. Keep typing to narrow the search.</p>
      )}
      {adminCut && (
        <p className="text-xs text-fg-faint">Showing the first {adminCut.n} of {adminCut.m} administrators.</p>
      )}

      <div role="status" aria-live="polite" className="sr-only">{liveText}</div>
    </div>
  )
}

const NOBODY_REASON =
  'Only staff members can have a key issued for them here. Administrators can make their own key, and requesters and service accounts cannot have keys.'
