import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { Button } from './button'
import { Badge } from './badge'
import { ConfirmDialog } from './confirm-dialog'

const classes = (ui: React.ReactElement) => (render(ui).container.firstElementChild!.className).split(' ')

describe('Button variants and sizes', () => {
  it.each([
    ['default', 'bg-primary'],
    ['destructive', 'bg-danger'],
    ['outline', 'border-input'],
    ['secondary', 'bg-secondary'],
    ['ghost', 'hover:bg-accent'],
    ['link', 'text-link'],
  ] as const)('%s', (variant, cls) => {
    expect(classes(<Button variant={variant}>x</Button>)).toContain(cls)
  })

  it.each([['default', 'h-10'], ['sm', 'h-8'], ['lg', 'h-11'], ['icon', 'w-10']] as const)('size %s', (size, cls) => {
    expect(classes(<Button size={size}>x</Button>)).toContain(cls)
  })
})

describe('Badge variants', () => {
  it.each([
    ['default', 'bg-primary'],
    ['secondary', 'bg-secondary'],
    ['destructive', 'bg-danger'],
    ['outline', 'text-foreground'],
    ['success', 'bg-success'],
    ['warning', 'bg-warning'],
  ] as const)('%s', (variant, cls) => {
    expect(classes(<Badge variant={variant}>x</Badge>)).toContain(cls)
  })
})

it('a pending confirm dialog disables Cancel as well as the confirm button', () => {
  render(<ConfirmDialog open isPending onOpenChange={vi.fn()} onConfirm={vi.fn()} title="Delete it?" />)
  for (const name of ['Cancel', 'Working…']) {
    expect((screen.getByRole('button', { name }) as HTMLButtonElement).disabled, name).toBe(true)
  }
})
