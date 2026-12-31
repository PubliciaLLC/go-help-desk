import { afterEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import axios from 'axios'

// What a guest is told when an upload or a follow-up is refused. The guest
// client is its own axios instance, so it is built here with an adapter that
// answers what the test says.

let answer: { status?: number; data?: unknown }
const create = axios.create.bind(axios)
vi.spyOn(axios, 'create').mockImplementation((config) =>
  create({
    ...config,
    adapter: (c: InternalAxiosRequestConfig) =>
      Promise.reject(
        answer.status === undefined
          ? new AxiosError('Network Error', 'ERR_NETWORK', c)
          : new AxiosError('refused', 'ERR_BAD_REQUEST', c, {}, {
              status: answer.status, statusText: '', headers: {}, config: c, data: answer.data,
            }),
      ),
  }),
)

const { createGuestFollowUp, uploadGuestAttachment, GuestFollowUpRateLimited, GuestFollowUpRefused, GuestUploadRefused } =
  await import('./guest')

afterEach(() => {
  answer = {}
})

const file = new File(['x'], 'a.txt')

describe('a refused guest upload', () => {
  it.each([
    ['the link is dead or uploads are off', 404, { error: { message: 'not found' } },
      'Files cannot be added to this ticket any more. The link may have been replaced, or attaching files may have been turned off.'],
    ['the server says why', 400, { error: { message: 'this instance does not accept .exe files' } }, 'this instance does not accept .exe files'],
    ['the server says nothing', 500, {}, 'The file could not be uploaded.'],
    ['there is no answer', undefined, undefined, 'The file could not be uploaded.'],
  ])('when %s', async (_name, status, data, words) => {
    answer = { status, data }
    const err = await uploadGuestAttachment('t', file).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(GuestUploadRefused)
    expect((err as Error).message).toBe(words)
  })
})

describe('a refused guest follow-up', () => {
  it('keeps a rate limit apart', async () => {
    answer = { status: 429 }
    await expect(createGuestFollowUp('t')).rejects.toBeInstanceOf(GuestFollowUpRateLimited)
  })

  it.each([404, 500, undefined])('is the one refusal otherwise (%s), with nothing the server said', async (status) => {
    answer = { status, data: { error: { message: 'a follow-up was already opened' } } }
    const err = await createGuestFollowUp('t').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(GuestFollowUpRefused)
    expect((err as Error).message).toBe('')
  })
})
