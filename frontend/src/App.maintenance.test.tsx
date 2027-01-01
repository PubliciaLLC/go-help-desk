import { afterEach, expect, it, vi } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import App from './App'
import { maintenance } from '@/lib/maintenance'

// #873: once this tab hears "maintenance", the app shows the maintenance screen
// in place of the router, and the router is not mounted at all. The pages that
// hold a one-time token in memory keep their page.

vi.mock('@tanstack/react-router', () => ({
  RouterProvider: () => <p>the router</p>,
}))
vi.mock('./router', () => ({ router: {} }))
vi.mock('./components/theme/ThemeController', () => ({ ThemeController: () => null }))
vi.mock('./components/ReauthDialog', () => ({ ReauthDialog: () => null }))

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
})

it('shows the router until the tab enters maintenance, then the maintenance screen alone', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 503 })))
  render(<App />)
  expect(screen.getByText('the router')).toBeTruthy()

  act(() => maintenance.enter())
  expect(screen.queryByText('the router')).toBeNull()
  expect(screen.getByRole('heading', { name: 'Maintenance in progress' })).toBeTruthy()
})

it('keeps a token page (the guest ticket) as it is during maintenance', async () => {
  window.history.replaceState({}, '', '/g')
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 503 })))
  render(<App />)
  act(() => maintenance.enter())
  expect(screen.getByText('the router')).toBeTruthy()
  expect(screen.queryByRole('heading', { name: 'Maintenance in progress' })).toBeNull()
})
