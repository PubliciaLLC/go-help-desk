import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { useAuthStore } from '@/store/auth'
import { router } from '@/router'
import { api } from '@/api/client'
import { RETURN_TO_AT_KEY, RETURN_TO_KEY, RETURN_TO_TTL_MS } from '@/lib/returnTo'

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
  // The router's own serializer would quote a value that parses as JSON
  // (`page=2` would come back as `page="2"`), and a `?` inside a value would be
  // cut: the stored address goes to `href` and is not taken apart.
  it.each([
    '/admin/users?page=2',
    '/tickets?q=a?b&page=2',
    '/tickets?flag=true&id=007&x=null&x=2',
    '/account',
  ])('sends the person back to %s exactly, and forgets it', async (back) => {
    signInAs('staff')
    sessionStorage.setItem(RETURN_TO_KEY, back)
    const thrown = (await runGuard().catch((e) => e)) as { options: { to?: unknown; search?: unknown } }
    expect(thrown).toMatchObject({ options: { href: back } })
    expect(thrown.options.to).toBeUndefined()
    expect(thrown.options.search).toBeUndefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    await expect(runGuard()).resolves.toBeUndefined()
  })

  it('does not follow an address that is older than fifteen minutes, and clears it', async () => {
    signInAs('staff')
    sessionStorage.setItem(RETURN_TO_KEY, '/admin/users')
    sessionStorage.setItem(RETURN_TO_AT_KEY, String(Date.now() - RETURN_TO_TTL_MS - 1000))
    await expect(runGuard()).resolves.toBeUndefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('never follows the sign-in page, in any case', async () => {
    signInAs('staff')
    sessionStorage.setItem(RETURN_TO_KEY, '/Login?error=x')
    await expect(runGuard()).resolves.toBeUndefined()
  })

  it('comes before the post-upgrade wizard: the person was in the middle of something', async () => {
    signInAs('admin')
    vi.spyOn(api, 'get').mockResolvedValue({ data: { staff_email_assigned_override: 'off' } } as never)
    sessionStorage.setItem(RETURN_TO_KEY, '/account')
    await expect(runGuard()).rejects.toMatchObject({ options: { href: '/account' } })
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
