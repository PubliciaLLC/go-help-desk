import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { useLinkedRow } from './useLinkedRow'

// A link to /admin/api-keys#key-<id> lands on a page whose rows are not there
// yet: they arrive with a fetch. The browser looks for the fragment once, at
// navigation, and :target is not updated by a client-side navigation at all, so
// the page finds the row itself, once it has rows.

// shown: the rows are on the page whether or not the page says it is ready,
// which is what a list refetching over rows it already has looks like.
function Rows({ ready, shown = ready }: { ready: boolean; shown?: boolean }) {
  const linked = useLinkedRow(ready)
  return (
    <ul>
      {shown && ['row-a', 'row-b'].map((id) => (
        <li key={id} id={id} data-linked={linked === id ? 'true' : undefined}>{id}</li>
      ))}
    </ul>
  )
}

const scrolled: string[] = []

function spyOnScroll() {
  scrolled.length = 0
  Element.prototype.scrollIntoView = vi.fn(function (this: Element) { scrolled.push(this.id) })
}

afterEach(() => {
  window.location.hash = ''
  // @ts-expect-error jsdom has none; the test installs one
  delete Element.prototype.scrollIntoView
})

describe('useLinkedRow', () => {
  it('scrolls to the row the address names and marks it, once the rows are there', () => {
    spyOnScroll()
    window.location.hash = '#row-b'
    const { rerender } = render(<Rows ready={false} />)
    expect(scrolled).toEqual([])

    rerender(<Rows ready />)
    expect(scrolled).toEqual(['row-b'])
    expect(screen.getByText('row-b').getAttribute('data-linked')).toBe('true')
    expect(screen.getByText('row-a').getAttribute('data-linked')).toBeNull()

    // Once: a page that renders again (a dialog opens) is not pulled back to it.
    rerender(<Rows ready />)
    rerender(<Rows ready />)
    expect(scrolled).toEqual(['row-b'])
  })

  it('waits for the page to say its rows are ready', () => {
    spyOnScroll()
    window.location.hash = '#row-a'
    const { rerender } = render(<Rows ready={false} shown />)
    expect(scrolled).toEqual([])
    expect(document.querySelector('[data-linked]')).toBeNull()
    rerender(<Rows ready shown />)
    expect(scrolled).toEqual(['row-a'])
  })

  it('does nothing without a fragment', () => {
    spyOnScroll()
    render(<Rows ready />)
    expect(scrolled).toEqual([])
    expect(document.querySelector('[data-linked]')).toBeNull()
  })

  it('does nothing for a row that is not there, or a fragment that is not a valid id', () => {
    spyOnScroll()
    for (const hash of ['#row-gone', '#%E0%A4%A']) {
      window.location.hash = hash
      const { unmount } = render(<Rows ready />)
      expect(scrolled).toEqual([])
      expect(document.querySelector('[data-linked]')).toBeNull()
      unmount()
    }
  })

  it('does not need scrollIntoView to mark the row', () => {
    window.location.hash = '#row-a'
    render(<Rows ready />)
    expect(screen.getByText('row-a').getAttribute('data-linked')).toBe('true')
  })
})
