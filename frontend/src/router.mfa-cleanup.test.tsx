import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { useAuthStore } from '@/store/auth'
import { router } from '@/router'
import { getMe } from '@/api/auth'
import { RETURN_TO_KEY } from '@/lib/returnTo'
import type { User } from '@/api/types'

// The boot check: a GET /me that says mfa_cleanup_required sends the app to the
// cleanup screen before any page renders. The cleanup route itself is never
// guarded, or it would send the person to itself.

vi.mock('@/api/auth', async (orig) => ({ ...(await orig<typeof import('@/api/auth')>()), getMe: vi.fn() }))
vi.mock('@/api/setup', () => ({ getSetupStatus: vi.fn().mockResolvedValue({ needed: false }) }))
vi.mock('@/api/admin', () => ({ getSettings: vi.fn().mockResolvedValue({}) }))

const USER: User = {
  id: 'u-1', email: 'someone@example.com', display_name: 'Someone', role: 'staff', mfa_enabled: true,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}

type Routes = Record<string, { options: { beforeLoad?: (a: never) => unknown; validateSearch?: (s: never) => unknown } }>
const routes = router.routesByPath as unknown as Routes

async function guardOf(path: string, ...args: unknown[]) {
  return routes[path].options.beforeLoad!(...(args as [never]))
}

const HERE = { location: { pathname: '/tickets', searchStr: '?page=2', href: '/tickets?page=2' } }

beforeEach(() => {
  useAuthStore.setState({ user: null })
  sessionStorage.clear()
})
afterEach(() => vi.restoreAllMocks())

describe('the boot check', () => {
  it('a signed-in page with no user loaded goes to the cleanup screen when /me says so', async () => {
    vi.mocked(getMe).mockResolvedValue({ ...USER, mfa_cleanup_required: true })
    const thrown = (await guardOf('/dashboard', HERE).catch((e) => e)) as { options: { to?: string } }
    expect(thrown.options.to).toBe('/mfa-cleanup')
  })

  it('a user already loaded that says so is sent to the cleanup screen too', async () => {
    useAuthStore.setState({ user: { ...USER, mfa_cleanup_required: true } })
    const thrown = (await guardOf('/tickets', HERE).catch((e) => e)) as { options: { to?: string } }
    expect(thrown.options.to).toBe('/mfa-cleanup')
    expect(getMe).not.toHaveBeenCalled()
  })

  it('remembers where the person was going, so a verified proof returns there', async () => {
    useAuthStore.setState({ user: { ...USER, mfa_cleanup_required: true } })
    const thrown = (await guardOf('/tickets', HERE).catch((e) => e)) as { options: { to?: string } }
    expect(thrown.options.to).toBe('/mfa-cleanup')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/tickets?page=2')
  })

  it('an ordinary session is let through', async () => {
    useAuthStore.setState({ user: { ...USER } })
    await expect(guardOf('/tickets', HERE)).resolves.toBeUndefined()
  })
})

describe('the cleanup route', () => {
  it('is outside the guards, so it cannot send the person to itself', () => {
    expect(routes['/mfa-cleanup']).toBeDefined()
    expect(routes['/mfa-cleanup'].options.beforeLoad).toBeUndefined()
  })

  it('reads ?removedPasskey=true and nothing else from the address', () => {
    const v = routes['/mfa-cleanup'].options.validateSearch!
    expect(v({ removedPasskey: 'true' } as never)).toEqual({ removedPasskey: true })
    expect(v({ removedPasskey: true } as never)).toEqual({ removedPasskey: true })
    expect(v({} as never)).toEqual({})
    expect(v({ removedPasskey: '1' } as never)).toEqual({ removedPasskey: true })
    expect(v({ removedPasskey: 'yes' } as never)).toEqual({})
  })
})

describe('the guest copy link (WP-24)', () => {
  it('/g has no guard, so a copy\'s own link opens with a restricted session in the browser', () => {
    expect(routes['/g']).toBeDefined()
    expect(routes['/g'].options.beforeLoad).toBeUndefined()
  })

  it('the cleanup screen is the only guarded place a restricted session is sent to, and /g is not it', async () => {
    useAuthStore.setState({ user: { ...USER, mfa_cleanup_required: true } })
    const thrown = (await guardOf('/tickets', HERE).catch((e) => e)) as { options: { to?: string } }
    expect(thrown.options.to).toBe('/mfa-cleanup')
  })
})
