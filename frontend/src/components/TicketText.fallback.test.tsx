import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import type { Root } from 'hast'

// A formatted post the page cannot draw shows its source, and the rest of the
// page stays up.

const formatMarkdown = vi.hoisted(() => vi.fn())
vi.mock('@/lib/markdownRunner', () => ({ formatMarkdown }))

import { TicketText } from './TicketText'

const BAD_TREE: Root = {
  type: 'root',
  children: [{ type: 'element', tagName: 'iframe', properties: {}, children: [] }],
}

// React reports an error a boundary caught; it is expected here.
beforeEach(() => { vi.spyOn(console, 'error').mockImplementation(() => {}) })
afterEach(() => vi.restoreAllMocks())

it('falls back to the source text and leaves the rest of the page alone', async () => {
  formatMarkdown.mockResolvedValue({ ok: true, tree: BAD_TREE, nodes: 1 })
  const { container } = render(
    <>
      <p>the next reply</p>
      <TicketText text="**bold** text" format="markdown" />
    </>,
  )
  // The error is what shows the bad tree was tried: before that the source is
  // on the page anyway, while the text waits to be formatted.
  await waitFor(() => expect(console.error).toHaveBeenCalled())
  expect(screen.getByText('**bold** text')).toBeTruthy()
  expect(screen.getByText('the next reply')).toBeTruthy()
  expect(container.querySelector('iframe, [data-md-body]')).toBeNull()
})
