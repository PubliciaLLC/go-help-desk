import { describe, expect, it } from 'vitest'
import { uploadKey } from './uploadKey'

describe('uploadKey', () => {
  it('tells two files of one name apart', () => {
    const file = new File(['x'], 'log.txt')
    expect(uploadKey(file, 0)).not.toBe(uploadKey(file, 1))
  })
})
