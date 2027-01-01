import { expect, it, vi } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import App from './App'
import { maintenance } from '@/lib/maintenance'

// #873: once this tab hears "maintenance", the app shows the maintenance screen
// in place of the router, and the router is not mounted at all.

vi.mock('@tanstack/react-router', () => ({
  RouterProvider: () => <p>the router</p>,
}))
vi.mock('./router', () => ({ router: {} }))
vi.mock('./components/theme/ThemeController', () => ({ ThemeController: () => null }))
vi.mock('./components/ReauthDialog', () => ({ ReauthDialog: () => null }))

it('shows the router until the tab enters maintenance, then the maintenance screen alone', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 503 })))
  render(<App />)
  expect(screen.getByText('the router')).toBeTruthy()

  act(() => maintenance.enter())
  expect(screen.queryByText('the router')).toBeNull()
  expect(screen.getByRole('heading', { name: 'Maintenance in progress' })).toBeTruthy()
  vi.unstubAllGlobals()
})
