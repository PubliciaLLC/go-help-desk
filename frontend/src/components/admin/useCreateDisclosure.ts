import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'

// The create form of an admin list sits behind a button in the page header
// (#871). The list is what a person comes for, so it is shown first; the form
// opens in place when asked for.
//
// `discard` clears the page's own form state. Cancel and Escape call it, so
// what was typed is gone when the form next opens. A create that succeeds
// closes the form with `created`, which also announces it through
// <CreateStatus>. An error leaves the form open: the page shows it inside.
export function useCreateDisclosure(discard: () => void) {
  const id = useId()
  const panelRef = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [status, setStatus] = useState('')

  // Focus goes to the form's first field on opening, and not on the page's
  // first control, so the person can start typing at once.
  useEffect(() => {
    if (!open) return
    panelRef.current?.querySelector<HTMLElement>('input, select, textarea')?.focus()
  }, [open])

  function show() {
    // Cleared first, so a second create announces again even if the text is the same.
    setStatus('')
    setOpen(true)
  }

  function cancel() {
    discard()
    setOpen(false)
  }

  function created(message: string) {
    setOpen(false)
    setStatus(message)
  }

  // Escape closes the form only where nothing inside it has used the key: a
  // picker that closes its own list calls preventDefault, and keeps the form.
  function onKeyDown(e: KeyboardEvent<HTMLElement>) {
    if (e.key === 'Escape' && !e.defaultPrevented) {
      e.preventDefault()
      cancel()
    }
  }

  return {
    open,
    status,
    show,
    cancel,
    created,
    // Spread on the header button. The button keeps its label; pressing it
    // again while the form is open is Cancel.
    buttonProps: {
      'aria-expanded': open,
      'aria-controls': `${id}-create`,
      onClick: () => (open ? cancel() : show()),
    },
    // Spread on the element that wraps the form.
    panelProps: {
      id: `${id}-create`,
      ref: panelRef,
      onKeyDown,
    },
  }
}
