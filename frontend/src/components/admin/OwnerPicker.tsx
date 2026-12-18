import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listUsersPage } from '@/api/admin'
import { Input } from '@/components/ui/input'
import type { AdminUser } from '@/api/types'

// Why a matching account cannot own a key issued from here, or null when it
// can. The server enforces the same rules (DESIGN: "An administrator can issue a
// key for a staff member, or for themselves"); this only says so before the
// request. A disabled account's keys are refused on every request.
function reasonIneligible(u: AdminUser): string | null {
  if (u.service_account) return 'Service account'
  if (u.disabled) return 'Disabled'
  if (u.role === 'admin') return 'Administrator: a key can be issued only for a staff member or yourself'
  if (u.role !== 'staff') return 'Requester'
  return null
}

const MIN_QUERY = 2
const PAUSE_MS = 250

// Pick the account a key is issued for (#450). Searched rather than listed: a
// help desk can have thousands of requesters, and the user list is paged.
// The search lists every matching account, and the ones that cannot be chosen
// are greyed with the reason (#868), so nobody has to guess why a name is gone.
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
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState<number | null>(null)
  const changeRef = useRef<HTMLButtonElement>(null)
  const justChosen = useRef(false)

  // Waits for a pause in typing so each keystroke is not a request.
  useEffect(() => {
    const t = setTimeout(() => setQ(text.trim()), PAUSE_MS)
    return () => clearTimeout(t)
  }, [text])

  // Once chosen the search box goes; focus moves to Change so it is not lost.
  useEffect(() => {
    if (value && justChosen.current) {
      justChosen.current = false
      changeRef.current?.focus()
    }
  }, [value])

  const typed = text.trim()
  const long = typed.length >= MIN_QUERY
  const debouncing = typed !== q
  const { data, isFetching, isError } = useQuery({
    queryKey: ['admin', 'users', 'issue-for', q],
    queryFn: () => listUsersPage(1, { q }),
    enabled: q.length >= MIN_QUERY && value === null,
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
          onClick={() => { onChange(null); setText('') }}
        >
          Change
        </button>
      </div>
    )
  }

  const searching = open && long && (debouncing || isFetching)
  // Only answers for what is typed now: a stale answer under a new query is not shown.
  const settled = open && long && !debouncing && !isFetching
  const rows = settled ? (data?.users ?? []) : []
  const choosable = rows.filter((u) => reasonIneligible(u) === null)
  const activeIdx = active !== null && active < choosable.length ? active : null
  const listOpen = rows.length > 0
  const optionId = (i: number) => `${listId}-${i}`
  const activeRow = activeIdx === null ? null : rows.indexOf(choosable[activeIdx])

  function choose(u: AdminUser) {
    justChosen.current = true
    setText('')
    setActive(null)
    setOpen(false)
    onChange(u)
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Escape') {
      if (open) {
        e.preventDefault()
        setOpen(false)
        setActive(null)
      }
      return
    }
    if (!listOpen) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActive(activeIdx === null ? 0 : Math.min(activeIdx + 1, choosable.length - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive(activeIdx === null ? choosable.length - 1 : Math.max(activeIdx - 1, 0))
    } else if (e.key === 'Enter' && activeIdx !== null) {
      e.preventDefault()
      choose(choosable[activeIdx])
    }
  }

  const liveText = !open || !long
    ? ''
    : searching
      ? 'Searching'
      : isError && settled
        ? 'Search failed'
        : listOpen
          ? `${rows.length} ${rows.length === 1 ? 'match' : 'matches'}`
          : settled
            ? 'No matches'
            : ''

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
      {settled && !isError && rows.length === 0 && (
        <div className="max-w-xs text-sm text-fg-faint">
          <p>No staff account matches &quot;{q}&quot;.</p>
          <p className="text-xs">Administrators, requesters and service accounts cannot own a key issued from here; leave the box empty for a key of your own.</p>
        </div>
      )}
      {settled && isError && <p className="text-sm text-danger-fg">The search failed. Type again to retry.</p>}

      {listOpen && (
        <ul
          id={listId}
          role="listbox"
          aria-label="Matching accounts"
          // Keeps focus in the box while a row is pressed, so the blur above does not close the list first.
          onMouseDown={(e) => e.preventDefault()}
          className="max-w-xs divide-y rounded border bg-card text-sm"
        >
          {rows.map((u, i) => {
            const why = reasonIneligible(u)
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

      <div role="status" aria-live="polite" className="sr-only">{liveText}</div>
    </div>
  )
}
