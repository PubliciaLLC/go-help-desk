import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'

// The create form of an admin list sits behind a button in the page header
// (#871). The list is what a person comes for, so it is shown first; the form
// opens in place when asked for.
//
// The header button reads `addLabel` while the form is closed and Cancel while
// it is open. Cancel and Escape discard the form, but only after asking when it
// is dirty (`isDirty`). A create that succeeds closes the form with `created`,
// announces it through <CreateStatus>, and moves focus to the result (the
// one-time secret, `resultId`) when the page shows one, else to the header
// button. While a create is in flight (`busy`) Cancel is disabled and Escape
// is ignored, so a late error cannot land after the form was discarded.
function focusFirstField(panelId: string) {
  document.getElementById(panelId)?.querySelector<HTMLElement>('input, select, textarea')?.focus()
}

export function useCreateDisclosure({
  addLabel,
  discard,
  isDirty,
  busy,
}: {
  addLabel: string
  // Clears the page's own form state.
  discard: () => void
  isDirty: () => boolean
  busy: boolean
}) {
  const id = useId()
  const panelId = `${id}-create`
  const triggerId = `${id}-trigger`
  const resultId = `${id}-result`
  // Elements are found by id, so no ref object reaches the page's render.
  const settle = useRef<'trigger' | 'result' | 'field' | null>(null)
  // The field the person was in when a dirty discard was asked about, so Keep
  // editing can put them back there.
  const fieldWhenAsked = useRef<HTMLElement | null>(null)
  const [open, setOpen] = useState(false)
  const [asking, setAsking] = useState(false)
  const [status, setStatus] = useState('')
  const [created, setCreated] = useState(0)

  // Focus goes to the form's first field on opening.
  useEffect(() => {
    if (open) focusFirstField(panelId)
  }, [open, panelId])

  // Where focus goes when the form closes: the result after a create, else the
  // header button.
  useEffect(() => {
    if (open) return
    const to = settle.current
    settle.current = null
    if (to === 'result') (document.getElementById(resultId) ?? document.getElementById(triggerId))?.focus()
    else if (to === 'trigger') document.getElementById(triggerId)?.focus()
  }, [open, created, resultId, triggerId])

  // Keep editing: the dialog closes and focus returns to the field.
  useEffect(() => {
    if (!asking && open && settle.current === 'field') {
      settle.current = null
      const el = fieldWhenAsked.current
      if (el && el.isConnected) el.focus()
      else focusFirstField(panelId)
      fieldWhenAsked.current = null
    }
  }, [asking, open, panelId])

  // The announcement goes after a few seconds, as the text is no longer news.
  useEffect(() => {
    if (!status) return
    const t = setTimeout(() => setStatus(''), 5000)
    return () => clearTimeout(t)
  }, [status])

  function show() {
    // Cleared first, so a second create announces again even if the text is the same.
    setStatus('')
    setOpen(true)
  }

  function discardNow() {
    settle.current = 'trigger'
    setAsking(false)
    discard()
    setOpen(false)
  }

  // Cancel and Escape: discard at once when the form is pristine, else ask.
  function requestCancel() {
    if (busy) return
    if (isDirty()) {
      const el = document.activeElement
      const panel = document.getElementById(panelId)
      fieldWhenAsked.current =
        el instanceof HTMLElement && panel?.contains(el) && el.matches('input, select, textarea') ? el : null
      setAsking(true)
      return
    }
    discardNow()
  }

  function keepEditing() {
    settle.current = 'field'
    setAsking(false)
  }

  function done(message: string) {
    settle.current = 'result'
    setOpen(false)
    setStatus(message)
    setCreated((n) => n + 1)
  }

  // Escape closes the form only where nothing inside it has used the key: a
  // picker that closes its own list calls preventDefault, and keeps the form.
  // An IME composition uses Escape to cancel its candidates, not the form.
  function onKeyDown(e: KeyboardEvent<HTMLElement>) {
    if (e.key !== 'Escape' || e.nativeEvent.isComposing || e.defaultPrevented) return
    e.preventDefault()
    requestCancel()
  }

  return {
    open,
    asking,
    status,
    resultId,
    // The header button's id: focus returns to it, and the page sets it there.
    triggerId,
    // The header button's label: Cancel while the form is open.
    label: open ? 'Cancel' : addLabel,
    show,
    requestCancel,
    done,
    // Spread on the header button (with `id={triggerId}`), and on an empty
    // state's button, which is rendered only while the form is closed.
    buttonProps: {
      'aria-expanded': open,
      'aria-controls': panelId,
      disabled: open && busy,
      onClick: () => (open ? requestCancel() : show()),
    },
    // Spread on the element that wraps the form.
    panelProps: {
      id: panelId,
      onKeyDown,
    },
    // Spread on the page's <ConfirmDialog> for the dirty-form question.
    discardProps: {
      open: asking,
      onOpenChange: (o: boolean) => { if (!o) keepEditing() },
      // Focus is put back by the effects above, not by the dialog.
      onCloseAutoFocus: (e: Event) => e.preventDefault(),
      title: 'Discard what you typed?',
      description: 'The form has not been saved. Discard it, or keep editing.',
      confirmLabel: 'Discard',
      cancelLabel: 'Keep editing',
      destructive: true,
      onConfirm: discardNow,
    },
  }
}
