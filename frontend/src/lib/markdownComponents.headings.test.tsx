import { expect, it } from 'vitest'
import { render } from '@testing-library/react'
import { markdownComponents } from './markdownComponents'

// A post's headings are all drawn at one size, and none as a page heading.
it('draws every heading level as the same small heading', () => {
  const drawn = (['h1', 'h2', 'h3', 'h4', 'h5', 'h6'] as const).map((level) => {
    const Heading = markdownComponents[level] as React.FC<{ children: string }>
    return render(<Heading>Title</Heading>).container.innerHTML
  })
  expect(new Set(drawn)).toEqual(new Set(['<h4 class="text-sm font-semibold">Title</h4>']))
})
