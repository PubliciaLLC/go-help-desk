import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { CreateStatus } from './CreateStatus'
import { useCreateDisclosure } from './useCreateDisclosure'

// A page-shaped harness: a header button, the panel with one field and a
// create, the polite region, and the dirty-form question. The hook is tested
// through the DOM it drives, which is what a person and a screen reader get.

type HarnessProps = {
  discard?: () => void
  isDirty?: () => boolean
  busy?: boolean
}

function Harness({ discard = () => {}, isDirty = () => false, busy = false }: HarnessProps) {
  const create = useCreateDisclosure({ addLabel: 'Add thing', discard, isDirty, busy })
  return (
    <>
      <button id={create.triggerId} {...create.buttonProps}>{create.label}</button>
      {create.open && (
        <div {...create.panelProps}>
          <input aria-label="Name" />
          <input aria-label="Notes" />
          <button onClick={() => create.done('Thing created')}>Save</button>
        </div>
      )}
      {create.status !== '' && <div id={create.resultId} tabIndex={-1}>Secret shown once</div>}
      <CreateStatus message={create.status} />
      <ConfirmDialog {...create.discardProps} />
    </>
  )
}

// The header button is the one that controls the panel.
function header() {
  return document.querySelector('button[aria-controls]') as HTMLButtonElement
}

function renderHarness(props: HarnessProps = {}) {
  return render(<Harness {...props} />)
}

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('useCreateDisclosure', () => {
  it('starts closed, labelled with addLabel', () => {
    renderHarness()
    expect(header().textContent).toBe('Add thing')
    expect(header().getAttribute('aria-expanded')).toBe('false')
    expect(screen.queryByLabelText('Name')).toBeNull()
  })

  it('opens on the header button, reads Cancel, and focuses the first field', async () => {
    renderHarness()
    await userEvent.click(header())
    expect(header().textContent).toBe('Cancel')
    expect(header().getAttribute('aria-expanded')).toBe('true')
    const controls = header().getAttribute('aria-controls')!
    expect(document.getElementById(controls)?.contains(screen.getByLabelText('Name'))).toBe(true)
    await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('Name')))
  })

  it('a pristine Cancel discards at once and returns focus to the header button', async () => {
    const discard = vi.fn()
    renderHarness({ discard })
    await userEvent.click(header())
    await userEvent.click(header())
    expect(discard).toHaveBeenCalledTimes(1)
    expect(screen.queryByLabelText('Name')).toBeNull()
    await waitFor(() => expect(document.activeElement).toBe(header()))
  })

  it('a dirty Cancel asks first; Keep editing keeps the form and focus returns to the field', async () => {
    const discard = vi.fn()
    renderHarness({ discard, isDirty: () => true })
    await userEvent.click(header())
    const field = screen.getByLabelText('Name')
    await userEvent.type(field, 'x')
    await userEvent.click(header())

    const dialog = await screen.findByRole('dialog', { name: 'Discard what you typed?' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep editing' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(discard).not.toHaveBeenCalled()
    expect(screen.getByLabelText('Name')).toBeTruthy()
    await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('Name')))
  })

  it('Keep editing returns focus to the field the person was in, not the first one', async () => {
    renderHarness({ isDirty: () => true })
    await userEvent.click(header())
    const notes = screen.getByLabelText('Notes')
    notes.focus()
    fireEvent.keyDown(notes, { key: 'Escape' })
    const dialog = await screen.findByRole('dialog', { name: 'Discard what you typed?' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep editing' }))
    await waitFor(() => expect(document.activeElement).toBe(notes))
  })

  it('Discard on the question clears the form and returns focus to the header button', async () => {
    const discard = vi.fn()
    renderHarness({ discard, isDirty: () => true })
    await userEvent.click(header())
    await userEvent.type(screen.getByLabelText('Name'), 'x')
    await userEvent.click(header())
    const dialog = await screen.findByRole('dialog', { name: 'Discard what you typed?' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Discard' }))
    await waitFor(() => expect(screen.queryByLabelText('Name')).toBeNull())
    expect(discard).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(document.activeElement).toBe(header()))
  })

  it('Escape on a pristine form closes it; on a dirty one it asks', async () => {
    renderHarness({ isDirty: () => false })
    await userEvent.click(header())
    fireEvent.keyDown(screen.getByLabelText('Name'), { key: 'Escape' })
    expect(screen.queryByLabelText('Name')).toBeNull()
  })

  it('Escape on a dirty form asks rather than closing', async () => {
    renderHarness({ isDirty: () => true })
    await userEvent.click(header())
    fireEvent.keyDown(screen.getByLabelText('Name'), { key: 'Escape' })
    expect(await screen.findByRole('dialog', { name: 'Discard what you typed?' })).toBeTruthy()
    expect(screen.getByLabelText('Name')).toBeTruthy()
  })

  it('Escape already used by something inside (defaultPrevented) does nothing', async () => {
    renderHarness()
    await userEvent.click(header())
    const field = screen.getByLabelText('Name')
    field.addEventListener('keydown', (e) => e.preventDefault())
    fireEvent.keyDown(field, { key: 'Escape' })
    expect(screen.getByLabelText('Name')).toBeTruthy()
  })

  it('Escape during IME composition does not close the form', async () => {
    renderHarness()
    await userEvent.click(header())
    fireEvent.keyDown(screen.getByLabelText('Name'), { key: 'Escape', isComposing: true })
    expect(screen.getByLabelText('Name')).toBeTruthy()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('while busy, Cancel is disabled and Escape does nothing', async () => {
    renderHarness({ busy: true })
    await userEvent.click(header())
    expect(header().disabled).toBe(true)
    fireEvent.keyDown(screen.getByLabelText('Name'), { key: 'Escape' })
    expect(screen.getByLabelText('Name')).toBeTruthy()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('done() closes the form, announces, and moves focus to the result', async () => {
    renderHarness()
    await userEvent.click(header())
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(screen.queryByLabelText('Name')).toBeNull()
    expect(await screen.findByText('Thing created')).toBeTruthy()
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Secret shown once'))
  })

  it('done() with no result on the page moves focus to the header button', async () => {
    // A page with no result element: the header button takes focus.
    function Plain() {
      const create = useCreateDisclosure({ addLabel: 'Add thing', discard: () => {}, isDirty: () => false, busy: false })
      return (
        <>
          <button id={create.triggerId} {...create.buttonProps}>{create.label}</button>
          {create.open && (
            <div {...create.panelProps}>
              <input aria-label="Name" />
              <button onClick={() => create.done('Thing created')}>Save</button>
            </div>
          )}
          <CreateStatus message={create.status} />
        </>
      )
    }
    render(<Plain />)
    const h = document.querySelector('button[aria-controls]') as HTMLButtonElement
    await userEvent.click(h)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(document.activeElement).toBe(h))
  })

  it('the announcement clears five seconds after it is made', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    renderHarness()
    fireEvent.click(header())
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(screen.getByText('Thing created')).toBeTruthy()
    act(() => { vi.advanceTimersByTime(5000) })
    expect(screen.queryByText('Thing created')).toBeNull()
  })
})
