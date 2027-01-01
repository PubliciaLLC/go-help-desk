import { expect, it } from 'vitest'
import { useAuthStore } from './auth'
import type { User } from '@/api/types'

it('holds nobody until a user is set, and nobody again once cleared', () => {
  const user = { id: 'u-1', email: 'a@example.com' } as User
  expect(useAuthStore.getState().user).toBeNull()

  useAuthStore.getState().setUser(user)
  expect(useAuthStore.getState().user).toBe(user)

  useAuthStore.getState().clear()
  expect(useAuthStore.getState().user).toBeNull()

  useAuthStore.getState().setUser(user)
  useAuthStore.getState().setUser(null)
  expect(useAuthStore.getState().user).toBeNull()
})
