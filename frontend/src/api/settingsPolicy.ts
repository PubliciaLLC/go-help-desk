import { api } from './client'

/**
 * Who may write each setting (1.3.0, C-04): `step_up` keys ask the person to
 * confirm it is them when saved; `server_kept` keys are written by the server
 * alone. Every other key needs a signed-in session and nothing more.
 */
export interface SettingsPolicy {
  step_up: string[]
  server_kept: string[]
  /**
   * Whether BASE_URL is an address an AI assistant can be sent to (https, or
   * this computer), and when it is not, why in a sentence. Optional: a
   * server that predates it reads as usable, so nothing is disabled on a guess.
   */
  connections_base_url?: { usable: boolean; reason: string }
  /** The address the server sees this browser at, and whether that is a proxy's. */
  your_address?: { address: string; looks_like_proxy: boolean }
}

export async function getSettingsPolicy(): Promise<SettingsPolicy> {
  const res = await api.get<SettingsPolicy>('/admin/settings/policy')
  return res.data
}
