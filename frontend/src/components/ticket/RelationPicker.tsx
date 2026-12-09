import { useRef, type KeyboardEvent } from 'react'
import type { Relation } from '@/lib/ticketSearch'

// WP-23: the requester's ticket list picker, bound to ?relation=. A radiogroup:
// one option is in the tab order, the arrow keys move and select (wrapping),
// Home and End go to the ends.

const RELATION_OPTIONS: { value: Relation; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'mine', label: 'My requests' },
  { value: 'cc', label: 'Copied to me' },
]

export function RelationPicker({
  value,
  onChange,
}: {
  value: Relation
  onChange: (next: Relation) => void
}) {
  const buttons = useRef<(HTMLButtonElement | null)[]>([])
  const n = RELATION_OPTIONS.length

  function go(index: number) {
    const i = ((index % n) + n) % n
    onChange(RELATION_OPTIONS[i].value)
    buttons.current[i]?.focus()
  }

  function onKeyDown(e: KeyboardEvent<HTMLButtonElement>, index: number) {
    switch (e.key) {
      case 'ArrowRight':
      case 'ArrowDown':
        e.preventDefault()
        go(index + 1)
        break
      case 'ArrowLeft':
      case 'ArrowUp':
        e.preventDefault()
        go(index - 1)
        break
      case 'Home':
        e.preventDefault()
        go(0)
        break
      case 'End':
        e.preventDefault()
        go(n - 1)
        break
    }
  }

  return (
    <div role="radiogroup" aria-label="Which tickets" className="inline-flex flex-wrap gap-2">
      {RELATION_OPTIONS.map((opt, i) => {
        const checked = opt.value === value
        return (
          <button
            key={opt.value}
            ref={(el) => {
              buttons.current[i] = el
            }}
            type="button"
            role="radio"
            aria-checked={checked}
            tabIndex={checked ? 0 : -1}
            onClick={() => onChange(opt.value)}
            onKeyDown={(e) => onKeyDown(e, i)}
            className={`rounded-md border px-3 py-1.5 text-sm ${
              checked ? 'border-fg font-semibold text-fg' : 'border-border text-fg-soft'
            }`}
          >
            {opt.label}
          </button>
        )
      })}
    </div>
  )
}
