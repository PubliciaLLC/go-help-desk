import { useQuery } from '@tanstack/react-query'
import { listMyConnections } from '@/api/connections'
import { useAuthStore } from '@/store/auth'

/** The key every reader of the person's own connections shares, so one request serves the page. */
export const MY_CONNECTIONS_KEY = ['me', 'connections']

/**
 * The person's own connections, and what the Account page should offer
 * because of them. The list is read whether or not connecting is switched on:
 * ending access is never switched off, so an app that outlived the switch is
 * still listed, and the "Also disconnect connected apps" box is still offered.
 *
 * `involved` is the one rule for both: the feature is on, or the person holds
 * a connection. A list that could not be read does not by itself make the
 * section appear: for a person the feature is off for, an unrelated failure
 * would show a stranger an error about something they never had. Where the
 * section is already shown (the feature is on, or a list was read earlier), the
 * failure is said in it.
 */
export function useMyConnections() {
  const user = useAuthStore((s) => s.user)
  const q = useQuery({ queryKey: MY_CONNECTIONS_KEY, queryFn: listMyConnections, enabled: user !== null })
  const list = q.data ?? []
  const enabled = user?.connections_enabled === true
  return {
    query: q,
    list,
    enabled,
    mcpUrl: user?.mcp_url,
    involved: enabled || list.length > 0,
  }
}
