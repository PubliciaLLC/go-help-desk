import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { AuditFeed } from './AuditFeed'

// A custom field value changed after the ticket was filed is in the feed as a
// sentence (1.3.0, H3): "Erik changed Asset tag". The entry never holds the
// value, only whether the field holds one, so nothing here shows a value.

afterEach(() => vi.restoreAllMocks())

function serve(entries: unknown[]) {
  vi.spyOn(api, 'get').mockResolvedValue({ data: entries } as never)
}

const at = '2026-10-20T10:00:00Z'
const side = (set: boolean) => ({ field_def_id: 'f-1', field_name: 'Asset tag', value_set: set })

describe('custom field changes in the activity feed', () => {
  it('says who changed which field', async () => {
    serve([{ id: 'a1', action: 'custom_field_changed', actor_id: 'u1', actor_name: 'Erik Test', created_at: at, before: side(false), after: side(true) }])
    renderWithQuery(<AuditFeed ticketId="t1" />)

    expect(await screen.findByText('Erik Test')).toBeTruthy()
    expect(screen.getByText('changed')).toBeTruthy()
    expect(screen.getByText('Asset tag')).toBeTruthy()
  })

  it('does not print the field id or the flag as a diff', async () => {
    serve([{ id: 'a1', action: 'custom_field_changed', actor_id: 'u1', actor_name: 'Erik Test', created_at: at, before: side(false), after: side(true) }])
    renderWithQuery(<AuditFeed ticketId="t1" />)

    await screen.findByText('changed')
    expect(screen.queryByText(/f-1/)).toBeNull()
    expect(screen.queryByText(/value_set/i)).toBeNull()
    expect(screen.queryByText(/value set/i)).toBeNull()
  })

  it('names no field to staff who are not shown the diff, and still says who', async () => {
    serve([{ id: 'a1', action: 'custom_field_changed', actor_id: 'u1', actor_name: 'Erik Test', created_at: at }])
    renderWithQuery(<AuditFeed ticketId="t1" />)

    expect(await screen.findByText('Erik Test')).toBeTruthy()
    expect(screen.getByText('changed a custom field')).toBeTruthy()
  })

  it('calls an actor whose account is gone someone', async () => {
    serve([{ id: 'a1', action: 'custom_field_changed', actor_id: 'u-gone', created_at: at, after: side(true) }])
    renderWithQuery(<AuditFeed ticketId="t1" />)
    expect(await screen.findByText('Someone')).toBeTruthy()
  })
})
