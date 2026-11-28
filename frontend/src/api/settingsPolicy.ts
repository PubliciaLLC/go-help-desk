import { api } from './client'

/**
 * Who may write each setting (1.3.0, C-04): `step_up` keys ask the person to
 * confirm it is them when saved; `server_kept` keys are written by the server
 * alone. Every other key needs a signed-in session and nothing more.
 */
export interface SettingsPolicy {
  step_up: string[]
  server_kept: string[]
}

export async function getSettingsPolicy(): Promise<SettingsPolicy> {
  const res = await api.get<SettingsPolicy>('/admin/settings/policy')
  return res.data
}
