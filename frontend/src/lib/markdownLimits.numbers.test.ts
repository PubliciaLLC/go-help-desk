import { describe, expect, it } from 'vitest'
import { isTooComplexToFormat } from './markdownLimits'

// The exact figures: each is allowed, one more is not. Written as numbers, so
// that changing a constant is noticed.
describe('the complexity limits', () => {
  it.each([
    // Alternating characters, so each one starts a run.
    ['4000 delimiter runs', (n: number) => '*_'.repeat(n).slice(0, n), 4000],
    ['3000 opening brackets', (n: number) => '['.repeat(n), 3000],
    ['20 nested quotes', (n: number) => '>'.repeat(n) + ' x', 20],
    ['20 nested list markers', (n: number) => '- '.repeat(n) + 'x', 20],
  ])('%s', (_name, text, limit) => {
    expect(isTooComplexToFormat(text(limit))).toBe(false)
    expect(isTooComplexToFormat(text(limit + 1))).toBe(true)
  })
})
