import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { useAuthStore } from '@/store/auth'
import { router } from '@/router'
import { api } from '@/api/client'
import { isPublicPath } from '@/lib/publicPaths'
import { ConnectPage } from '@/pages/ConnectPage'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// H6: /connect is where an app sends a person. It is public (the page decides
// for itself whether it needs a session, and must theme before one exists), and
// a sign-in that was interrupted on the way there comes back to it.

type Route = { options: { beforeLoad?: (a: never) => unknown; component?: unknown } }
const route = (path: string) => (router.routesByPath as Record<string, Route>)[path]

function signInAs(role: 'admin' | 'staff' | 'user') {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'someone@example.com', display_name: 'Someone', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

beforeEach(() => {
  useAuthStore.setState({ user: null })
  sessionStorage.clear()
})
afterEach(() => {
  vi.restoreAllMocks()
  sessionStorage.clear()
})

describe('the /connect route', () => {
  it('is registered and renders the consent page', () => {
    expect(route('/connect')).toBeTruthy()
    expect(route('/connect').options.component).toBe(ConnectPage)
  })

  it('is public: no sign-in guard, and the shell treats it as a page without a sidebar', async () => {
    expect(route('/connect').options.beforeLoad).toBeUndefined()
    expect(isPublicPath('/connect')).toBe(true)
    expect(isPublicPath('/connect/')).toBe(true)
  })
})

describe('landing on the dashboard after a sign-in that began elsewhere', () => {
  const guard = () => route('/dashboard').options.beforeLoad!({} as never)

  it('goes back to where the person was going, query included, and clears it', async () => {
    signInAs('user')
    sessionStorage.setItem(RETURN_TO_KEY, '/connect?request=abc123')
    await expect(guard()).rejects.toMatchObject({ options: { href: '/connect?request=abc123' } })
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it.each(['//evil.example', '/\\evil.example', '/%09', 'https://evil.example/'])(
    'ignores and clears %j, and lands on the dashboard',
    async (bad) => {
      signInAs('user')
      sessionStorage.setItem(RETURN_TO_KEY, bad)
      await expect(guard()).resolves.toBeUndefined()
      expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    },
  )

  it('comes before the administrator wizard, which is asked at the next landing', async () => {
    signInAs('admin')
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: {} })
    sessionStorage.setItem(RETURN_TO_KEY, '/connect?request=abc123')
    await expect(guard()).rejects.toMatchObject({ options: { href: '/connect?request=abc123' } })
    expect(get).not.toHaveBeenCalledWith('/admin/settings')
  })

  it('does nothing when there is nothing to go back to', async () => {
    signInAs('user')
    await expect(guard()).resolves.toBeUndefined()
  })
})
