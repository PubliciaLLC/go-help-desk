import { beforeEach, describe, expect, it, vi } from 'vitest'
import { router } from '@/router'
import { getSetupStatus } from '@/api/setup'

// /setup is open only while the install has no users, and / sends people to
// whichever of setup and the dashboard applies.

vi.mock('@/api/setup', () => ({ getSetupStatus: vi.fn() }))

type Routes = Record<string, { options: { beforeLoad?: () => Promise<unknown> } }>
const routes = router.routesByPath as unknown as Routes

/** Where the route's guard redirects to, or undefined when it lets people in. */
async function redirectOf(path: string): Promise<string | undefined> {
  try {
    await routes[path].options.beforeLoad!()
    return undefined
  } catch (e) {
    return (e as { options: { to: string } }).options.to
  }
}

beforeEach(() => vi.mocked(getSetupStatus).mockReset())

describe.each([
  { path: '/setup', needed: true, to: undefined },
  { path: '/setup', needed: false, to: '/login' },
  { path: '/', needed: true, to: '/setup' },
  { path: '/', needed: false, to: '/dashboard' },
])('$path when setup needed is $needed', ({ path, needed, to }) => {
  it(to ? `goes to ${to}` : 'opens', async () => {
    vi.mocked(getSetupStatus).mockResolvedValue({ needed } as Awaited<ReturnType<typeof getSetupStatus>>)
    expect(await redirectOf(path)).toBe(to)
  })
})
