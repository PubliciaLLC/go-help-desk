import { api } from './client'
import type { User } from './types'

export interface SetupStatus {
  needed: boolean
  /** The server was started with SETUP_TOKEN, so setup must send it. Absent from a server that predates it: read as false. */
  token_required?: boolean
}

export async function getSetupStatus(): Promise<SetupStatus> {
  const res = await api.get<SetupStatus>('/setup/status')
  return res.data
}

export async function setupAdmin(
  email: string,
  displayName: string,
  password: string,
  /**
   * The instance's first category. Sent with setup rather than left for
   * later because a ticket cannot be filed without one, and setup is the only
   * moment anybody is being asked to configure anything — before this, a
   * fresh instance answered `400 category_id is required` to the first ticket
   * its new administrator tried to file (#323).
   *
   * Optional here: the server names it for you when it is blank.
   */
  category?: string,
  /**
   * Whether "Check for new releases" was ticked (#170). Pass it only
   * when ticked: absent means off, and an unticked box sends nothing.
   */
  updateCheck?: boolean,
  /**
   * The operator's SETUP_TOKEN, sent as `setup_token` (403 `setup_token_invalid`
   * when missing or wrong). Pass it only when the status said it is required.
   */
  setupToken?: string,
): Promise<User> {
  const res = await api.post<User>('/setup', {
    email,
    display_name: displayName,
    password,
    category,
    update_check: updateCheck,
    setup_token: setupToken,
  })
  return res.data
}
