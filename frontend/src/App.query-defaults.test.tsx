import { expect, it, vi } from 'vitest'
import { render } from '@testing-library/react'
import { useQueryClient } from '@tanstack/react-query'
import App from './App'

// The app's query defaults, read from inside the app's own provider.

const seen = vi.hoisted(() => ({ defaults: undefined as unknown }))
vi.mock('@tanstack/react-router', () => ({
  RouterProvider: function Probe() {
    seen.defaults = useQueryClient().getDefaultOptions().queries
    return null
  },
}))
vi.mock('./router', () => ({ router: {} }))
vi.mock('./components/theme/ThemeController', () => ({ ThemeController: () => null }))
vi.mock('./components/ReauthDialog', () => ({ ReauthDialog: () => null }))

it('retries a query once and keeps it fresh for 30 seconds', () => {
  render(<App />)
  expect(seen.defaults).toEqual({ retry: 1, staleTime: 30_000 })
})
