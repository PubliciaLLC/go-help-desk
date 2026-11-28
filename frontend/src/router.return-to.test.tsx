import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { useAuthStore } from '@/store/auth'
import { router } from '@/router'
import { api } from '@/api/client'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// "Sign in again with <provider>" leaves the SPA and comes back to the dashboard
// route; the dashboard route takes the person back to the page they were on, and
// forgets it, so an old address never steers a later sign-in.

function signInAs(role: 'admin' | 'staff') {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'someone@example.com', display_name: 'Someone', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

async function runGuard() {
  const route = (router.routesByPath as Record<string, { options: { beforeLoad?: (a: never) => unknown } }>)['/dashboard']
  return route.options.beforeLoad!({} as never)
}

beforeEach(() => {
  sessionStorage.clear()
  useAuthStore.setState({ user: null })
  vi.spyOn(api, 'get').mockResolvedValue({ data: { post_upgrade_130_seen: true } } as never)
})
afterEach(() => vi.restoreAllMocks())

describe('the dashboard route after a re-authentication', () => {
  it('sends the person back to the page, with its query, and forgets it', async () => {
    signInAs('staff')
    sessionStorage.setItem(RETURN_TO_KEY, '/admin/users?page=2')
    await expect(runGuard()).rejects.toMatchObject({ options: { to: '/admin/users', search: { page: '2' } } })
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    await expect(runGuard()).resolves.toBeUndefined()
  })

  it('comes before the post-upgrade wizard: the person was in the middle of something', async () => {
    signInAs('admin')
    vi.spyOn(api, 'get').mockResolvedValue({ data: { staff_email_assigned_override: 'off' } } as never)
    sessionStorage.setItem(RETURN_TO_KEY, '/account')
    await expect(runGuard()).rejects.toMatchObject({ options: { to: '/account' } })
  })

  it('ignores an address that is not a path on this site, and clears it', async () => {
    signInAs('staff')
    sessionStorage.setItem(RETURN_TO_KEY, '//evil.example/x')
    await expect(runGuard()).resolves.toBeUndefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('does nothing when nothing was remembered', async () => {
    signInAs('staff')
    await expect(runGuard()).resolves.toBeUndefined()
  })
})
