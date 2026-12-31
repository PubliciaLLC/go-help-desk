import { describe, expect, it } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { useUrlToken } from './useUrlToken'

describe('useUrlToken', () => {
  it('keeps the token it read after removing it from the address, with the rest left alone', async () => {
    window.history.replaceState({}, '', '/reset-password?token=abc&x=1#top')
    const { result, rerender } = renderHook(() => useUrlToken())
    await waitFor(() => expect(window.location.search).toBe('?x=1'))
    rerender()
    expect(result.current).toBe('abc')
    expect(window.location.hash).toBe('#top')
  })

  it('reads the token after the #, and removes it from there', async () => {
    window.history.replaceState({}, '', '/reset-password?x=1#token=abc')
    const { result } = renderHook(() => useUrlToken())
    await waitFor(() => expect(window.location.hash).toBe(''))
    expect(window.location.search).toBe('?x=1')
    expect(result.current).toBe('abc')
  })

  it('is empty, and leaves the address alone, when there is none', () => {
    window.history.replaceState({}, '', '/reset-password?x=1')
    const { result } = renderHook(() => useUrlToken())
    expect(result.current).toBe('')
    expect(window.location.search).toBe('?x=1')
  })
})
