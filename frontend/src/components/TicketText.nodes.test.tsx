import { afterEach, expect, it, vi } from 'vitest'
import { act, render } from '@testing-library/react'
import { TicketText } from './TicketText'
import { pageBudget } from '@/lib/pageBudget'

// The page holds 300,000 formatted nodes and no more. TicketText.page.test.tsx
// covers what happens past it; this is the figure.

const formatMarkdown = vi.hoisted(() => vi.fn())
vi.mock('@/lib/markdownRunner', () => ({ formatMarkdown }))

afterEach(() => pageBudget.release(pageBudget.used))

it.each([
  [300_000, true],
  [300_001, false],
])('a post of %s nodes is formatted: %s', async (nodes, formatted) => {
  formatMarkdown.mockResolvedValue({ ok: true, tree: { type: 'root', children: [] }, nodes })
  const { container } = render(<TicketText text="x" format="markdown" />)
  await act(async () => {})
  expect(container.querySelector('[data-md-body]') !== null).toBe(formatted)
  expect(pageBudget.used).toBe(formatted ? nodes : 0)
})
