import { useId, useState, type KeyboardEvent } from 'react'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

// WP-23: the "Copy recipients" chips on the new-ticket form. Each address is a
// chip with its text and a remove button named for it. The chip the server
// refuses (a 422 naming cc[n]) is marked, and the message is linked to it.

export interface CCChipsProps {
  value: string[]
  onChange: (next: string[]) => void
  // The most addresses one ticket may hold, from /site. Absent is no limit shown.
  max?: number
  // The chip at fault, and why, from a refused create.
  errorIndex?: number
  errorMessage?: string
  disabled?: boolean
}

export function CCChips({ value, onChange, max, errorIndex, errorMessage, disabled }: CCChipsProps) {
  const [draft, setDraft] = useState('')
  const [note, setNote] = useState('')
  const uid = useId()
  const inputId = `${uid}-input`
  const helpId = `${uid}-help`
  const errorId = `${uid}-error`
  const full = max !== undefined && value.length >= max
  const marked = errorIndex !== undefined && errorMessage ? errorIndex : undefined

  // An address already on the list is not added twice; the draft is cleared
  // either way, so Enter always does what it says.
  function commit() {
    const address = draft.trim()
    if (address === '') return
    setDraft('')
    if (full) {
      setNote(`No more than ${max} addresses on one ticket.`)
      return
    }
    setNote('')
    if (value.some((v) => v.toLowerCase() === address.toLowerCase())) return
    onChange([...value, address])
  }

  // Enter and comma add the address. Enter would otherwise submit the form.
  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault()
      commit()
    }
  }

  const describedBy = [helpId, note ? `${uid}-note` : '', marked !== undefined ? errorId : '']
    .filter(Boolean)
    .join(' ')

  return (
    <div className="space-y-2">
      <Label htmlFor={inputId}>Copy recipients</Label>
      {value.length > 0 && (
        <ul className="flex flex-wrap gap-2">
          {value.map((address, i) => {
            const invalid = i === marked
            return (
              <li
                key={`${i}-${address}`}
                data-invalid={invalid ? 'true' : undefined}
                className={`flex items-center gap-1 rounded-full border px-3 py-1 text-sm text-fg ${
                  invalid ? 'border-danger-fg' : 'border-border'
                }`}
              >
                <span>{address}</span>
                <button
                  type="button"
                  aria-label={`Remove ${address}`}
                  aria-describedby={invalid ? errorId : undefined}
                  disabled={disabled}
                  onClick={() => onChange(value.filter((_, j) => j !== i))}
                  className="px-1 text-fg-soft hover:text-fg"
                >
                  ×
                </button>
              </li>
            )
          })}
        </ul>
      )}
      <Input
        id={inputId}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={onKeyDown}
        onBlur={commit}
        disabled={disabled || full}
        aria-describedby={describedBy}
        autoComplete="off"
        placeholder="name@example.com"
      />
      <p id={helpId} className="text-xs text-fg-soft">
        Type an address, then press Enter or comma. Each person is sent the ticket&apos;s updates.
        {max !== undefined && ` Up to ${max} addresses.`}
      </p>
      {note && <p id={`${uid}-note`} className="text-xs text-fg-soft">{note}</p>}
      {marked !== undefined && (
        <p id={errorId} role="alert" className="text-sm text-danger-fg">{errorMessage}</p>
      )}
    </div>
  )
}
