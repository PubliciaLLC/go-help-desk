import { describe, expect, it } from 'vitest'
import type { WebhookConfig } from '@/api/types'
import { emptyForm, fromHook, toInput } from './webhookForm'

const hook = (h: Partial<WebhookConfig>) =>
  ({ id: 'h', url: 'https://example.com/x', events: ['ticket.created'], enabled: true, ...h }) as WebhookConfig

describe('the webhook form', () => {
  it('reads a hook with no events as all events, and sends "*"', () => {
    const f = fromHook(hook({ events: [] }))
    expect(f.all).toBe(true)
    expect(toInput(f).events).toEqual(['*'])
  })

  it('sends no secret and no filter when neither was given', () => {
    const sent = toInput(fromHook(hook({})))
    expect(sent).not.toHaveProperty('secret')
    expect(sent).not.toHaveProperty('filter')
  })

  it('sends the empty filter when an edit cleared the last condition', () => {
    const f = fromHook(hook({ filter: { category_ids: ['c'], priorities: [], group_ids: [], invert: true } }))
    expect(toInput({ ...f, categoryIds: [] }).filter).toEqual({ category_ids: [], priorities: [], group_ids: [], invert: false })
  })

  it('leaves out an address the server sent only masked', () => {
    expect(toInput({ ...emptyForm, urlMasked: 'https://example.com/…' })).not.toHaveProperty('url')
  })
})
