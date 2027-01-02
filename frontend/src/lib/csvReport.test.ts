import { describe, expect, it } from 'vitest'
import { reportCsv, reportFileName } from './csvReport'

const row = { line: 2, email: 'a@example.com', display_name: 'Ann', role: 'user' as const, result: 'created' as const, reason: '' }

const cell = (name: string) => reportCsv([{ ...row, display_name: name }]).split('\r\n')[1]

describe('the import report', () => {
  it('has a BOM, a header and CRLF lines', () => {
    expect(reportCsv([row])).toBe(
      '\uFEFFline,email,display_name,role,result,reason\r\n2,a@example.com,Ann,requester,created,\r\n',
    )
  })

  it.each(['=', '+', '-', '@', '\t', '\r'])('keeps a cell starting with %j from being read as a formula', (c) => {
    expect(cell(`${c}1`)).toContain(`'${c}1`)
  })

  it('guards the address too', () => {
    expect(reportCsv([{ ...row, email: '-x@example.com' }])).toContain(",'-x@example.com,")
  })

  it.each([
    ['Lee, Bo', '"Lee, Bo"'],
    ['say "hi"', '"say ""hi"""'],
    ['a;b', '"a;b"'],
    ['a\nb', '"a\nb"'],
  ])('quotes %j', (name, want) => {
    expect(cell(name)).toContain(want)
  })

  it('is named by the local date and time', () => {
    expect(reportFileName(new Date(2027, 0, 2, 3, 4))).toBe('user-import-20270102-0304.csv')
  })
})
