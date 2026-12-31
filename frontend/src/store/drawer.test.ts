import { describe, expect, it } from 'vitest'
import { useDrawerStore } from './drawer'

describe('drawer store', () => {
  it('starts closed, and opens and closes', () => {
    expect(useDrawerStore.getState().open).toBe(false)
    useDrawerStore.getState().setOpen(true)
    expect(useDrawerStore.getState().open).toBe(true)
    useDrawerStore.getState().setOpen(false)
    expect(useDrawerStore.getState().open).toBe(false)
  })
})
