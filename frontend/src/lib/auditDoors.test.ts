import { describe, expect, it } from 'vitest'
import { AUDIT_VIAS } from '@/api/types'
import { DOOR_LABELS } from './auditDoors'

describe('DOOR_LABELS', () => {
  it('names every door the filter offers, in its order, and nothing else', () => {
    expect(Object.keys(DOOR_LABELS)).toEqual([...AUDIT_VIAS])
  })

  it('says each as the chip does: "via ..."', () => {
    for (const label of Object.values(DOOR_LABELS)) expect(label).toMatch(/^via \S/)
  })
})
