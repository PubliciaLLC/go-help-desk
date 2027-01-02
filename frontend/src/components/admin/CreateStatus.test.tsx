import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/react'
import { CreateStatus } from './CreateStatus'

// The polite region every admin create form announces through (#871).

describe('CreateStatus', () => {
  it('is mounted as a polite live region before any text, and empty when nothing was announced', () => {
    render(<CreateStatus message="" />)
    const region = document.querySelector('[aria-live="polite"]')
    expect(region).toBeTruthy()
    expect(region!.textContent).toBe('')
  })

  it('shows the message inside the live region, and clears when the message is cleared', () => {
    const { rerender } = render(<CreateStatus message="Key created" />)
    expect(document.querySelector('[aria-live="polite"]')!.textContent).toBe('Key created')
    rerender(<CreateStatus message="" />)
    expect(document.querySelector('[aria-live="polite"]')!.textContent).toBe('')
  })
})
