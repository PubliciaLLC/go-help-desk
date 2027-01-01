import { afterEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/store/auth'
import { router } from '@/router'
import { api } from '@/api/client'

// Post-upgrade wizard note, edge case 7: unlike the dashboard, the wizard's own
// guard does not let anyone through when the settings cannot be read.

afterEach(() => vi.restoreAllMocks())

it('fails the /after-upgrade route when the settings cannot be read', async () => {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  const failure = new Error('settings unreadable')
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    url === '/admin/settings' ? Promise.reject(failure) : Promise.resolve({ data: {} })) as never)
  const route = (router.routesByPath as unknown as Record<string, { options: { beforeLoad: (a: never) => unknown } }>)['/after-upgrade']

  await expect(route.options.beforeLoad({} as never)).rejects.toBe(failure)
})
