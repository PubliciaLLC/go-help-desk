import { expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { CustomFieldInput } from './CustomFieldInput'

it.each([
  ['text', 'INPUT', '40'],
  ['textarea', 'TEXTAREA', '40'],
  ['number', 'INPUT', null],
] as const)('%s: the right control, with its limit', (type, tag, limit) => {
  const onChange = vi.fn()
  render(<CustomFieldInput id="f" type={type} maxLength={40} value="" onChange={onChange} />)
  const el = document.getElementById('f')!
  expect(el.tagName).toBe(tag)
  expect(el.getAttribute('maxlength')).toBe(limit)
  fireEvent.change(el, { target: { value: '7' } })
  expect(onChange).toHaveBeenCalledWith('7')
})

it('select: offers the options after an empty choice, and can be disabled', () => {
  render(<CustomFieldInput id="f" type="select" options={['A', 'B']} value="" onChange={() => {}} disabled />)
  expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Select…', 'A', 'B'])
  expect(screen.getByRole<HTMLSelectElement>('combobox').disabled).toBe(true)
})
