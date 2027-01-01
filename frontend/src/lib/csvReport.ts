// The report of a CSV user import (#876), built in the browser: the server
// keeps nothing. It holds addresses and never a password.
import { formulaSafe } from '@/lib/kpi'

export interface ReportRow {
  line: number
  email: string
  display_name: string
  role: 'user' | 'staff' | ''
  result: string
  reason: string
}

/** The role as the screen and the file name it; the server takes both words. */
export function roleName(role: 'user' | 'staff' | ''): string {
  return role === 'user' ? 'requester' : role
}

// Guard first, then quote. `;` is quoted too: it separates cells in a
// spreadsheet set to another locale.
const field = (value: string) => {
  const s = formulaSafe(value)
  return /[",;\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

export function reportCsv(rows: ReportRow[]): string {
  const lines = rows.map((r) =>
    [String(r.line), r.email, r.display_name, roleName(r.role), r.result, r.reason].map(field).join(','))
  // The byte order mark is for Excel.
  return `\uFEFF${['line,email,display_name,role,result,reason', ...lines].join('\r\n')}\r\n`
}

export function reportFileName(now: Date): string {
  const two = (n: number) => String(n).padStart(2, '0')
  return `user-import-${now.getFullYear()}${two(now.getMonth() + 1)}${two(now.getDate())}`
    + `-${two(now.getHours())}${two(now.getMinutes())}.csv`
}
