import type { MyAPIKey, User } from '@/api/types'

/**
 * Whether the API keys section is on the Account page: the keys were read, and
 * the person can create one or still holds one. One rule for the section and for
 * the "Sign out everywhere" confirmation that links to it.
 */
export function showsApiKeys(user: User | null, keys: { isSuccess: boolean; data?: MyAPIKey[] }): boolean {
  return keys.isSuccess && (user?.can_create_api_keys === true || (keys.data?.length ?? 0) > 0)
}
