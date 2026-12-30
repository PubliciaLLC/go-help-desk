import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { AxiosError } from 'axios'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { getMe } from '@/api/auth'
import { useAuthStore } from '@/store/auth'
import { router } from '@/router'

vi.mock('@/api/auth', async (orig) => ({ ...(await orig<typeof import('@/api/auth')>()), getMe: vi.fn() }))

const refused = (status: number) =>
  new AxiosError('x', undefined, undefined, undefined, { status, data: {} } as never)

type Guard = { options: { beforeLoad: (a: unknown) => Promise<unknown> } }
const account = () => (router.routesByPath as unknown as Record<string, Guard>)['/account'].options
  .beforeLoad({ location: { pathname: '/account', searchStr: '' } })

beforeEach(() => useAuthStore.setState({ user: null }))
afterEach(() => vi.restoreAllMocks())

describe('when GET /me fails', () => {
  it.each([401, 403, 429])('a %s goes to the sign-in page', async (status) => {
    vi.mocked(getMe).mockRejectedValue(refused(status))
    await expect(account()).rejects.toMatchObject({ options: { to: '/login' } })
  })

  it.each([['a 500', refused(500)], ['no answer', new AxiosError('Network Error')]])('%s is not a sign-out', async (_n, err) => {
    vi.mocked(getMe).mockRejectedValue(err)
    await expect(account()).rejects.toBe(err)
  })

  it('shows a page that says so, with a reload', async () => {
    vi.mocked(getMe).mockRejectedValue(refused(503))
    await router.navigate({ to: '/account' })
    render(<QueryClientProvider client={new QueryClient()}><RouterProvider router={router} /></QueryClientProvider>)
    expect(await screen.findByRole('heading', { name: 'This page could not be loaded' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Reload the page' })).toBeTruthy()
  })
})
