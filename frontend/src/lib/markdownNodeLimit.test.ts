import { expect, it } from 'vitest'
import { FormatRefused, MAX_NODES, markdownToHast } from './markdownCore'
import { MAX_FORMATTED_CHARS } from './markdownLimits'

// A short text can become a very large page: each of these three-character
// paragraphs is three nodes. Over the limit it is refused, and shown as written.
const paragraphs = (n: number) => 'a\n\n'.repeat(n)

it('refuses a result over the node limit, from text short enough to be formatted', () => {
  const text = paragraphs(Math.ceil(MAX_NODES / 3) + 10)
  expect(text.length).toBeLessThan(MAX_FORMATTED_CHARS)
  expect(() => markdownToHast(text)).toThrow(FormatRefused)
})

it('formats a large result that is under the limit', () => {
  expect(markdownToHast(paragraphs(10_000)).children.length).toBeGreaterThanOrEqual(10_000)
})
