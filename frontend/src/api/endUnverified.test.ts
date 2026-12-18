import { describe, expect, it, afterEach, beforeEach } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { api } from './client'
import { endUnverifiedSessions } from './endUnverified'

// The cleanup screen's Choice 2. The box is unticked by default, so a request
// that did not tick it must send an empty body, not `disconnect_apps: false`.

let calls: InternalAxiosRequestConfig[]
const originalAdapter = api.defaults.adapter

beforeEach(() => {
  calls = []
  api.defaults.adapter = async (config) => {
    calls.push(config)
    const data = { sessions_ended: 2, connections_ended: 0, signed_out: true }
    const response = { data, status: 200, statusText: 'OK', headers: {}, config }
    return response as never
  }
})

afterEach(() => {
  api.defaults.adapter = originalAdapter
})

describe('endUnverifiedSessions', () => {
  it('posts to the end-unverified route with an empty body when the box is not ticked', async () => {
    await endUnverifiedSessions({})
    expect(calls).toHaveLength(1)
    expect(calls[0].method).toBe('post')
    expect(calls[0].url).toBe('/me/sessions/end-unverified')
    expect(JSON.parse(calls[0].data as string)).toEqual({})
  })

  it('sends disconnect_apps only when it is ticked', async () => {
    await endUnverifiedSessions({ disconnectApps: false })
    expect(JSON.parse(calls[0].data as string)).toEqual({})
    await endUnverifiedSessions({ disconnectApps: true })
    expect(JSON.parse(calls[1].data as string)).toEqual({ disconnect_apps: true })
  })

  it('answers the server counts and whether the caller was signed out', async () => {
    const got = await endUnverifiedSessions({ disconnectApps: true })
    expect(got).toEqual({ sessions_ended: 2, connections_ended: 0, signed_out: true })
  })

  it('lets a refusal through to the caller (409 no_second_factor)', async () => {
    api.defaults.adapter = async (config) => {
      const response = {
        data: { error: { code: 'no_second_factor', message: 'Add a second step first.' } },
        status: 409, statusText: 'Conflict', headers: {}, config,
      }
      throw new AxiosError('failed', '409', config, null, response as never)
    }
    await expect(endUnverifiedSessions({})).rejects.toMatchObject({ response: { status: 409 } })
  })
})
