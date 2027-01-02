import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { isAxiosError } from 'axios'
import {
  confirmUserImport, previewUserImport, IMPORT_CHUNK_ROWS,
  type ImportConfirmRow, type ImportMode, type ImportPreview, type ImportPreviewRow, type ImportRole,
} from '@/api/admin'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import { reportCsv, reportFileName, roleName } from '@/lib/csvReport'
import { saveDataUrl } from '@/lib/saveFile'

// Admin -> Users -> Import users (#876). The server keeps nothing between the
// preview and the confirm calls, so this page holds the rows, sends them a
// chunk at a time and builds the report itself.
//
// There is deliberately no text or password input here: a password manager has
// nothing to fill (#870).

type Step = 'choose' | 'preview' | 'progress' | 'result'
type Outcome = 'created' | 'exists' | 'error' | 'not_run'

const HEADINGS = { choose: 'Choose a file', preview: 'Preview', progress: 'Creating accounts' }

const MODES: { value: ImportMode; label: string }[] = [
  { value: 'generate', label: 'Generate a password for each person (they choose their own with Forgot password)' },
  { value: 'none', label: 'No password: these people sign in with single sign-on' },
]

const OUTCOME_LABEL: Record<Outcome, string> = {
  created: 'Created', exists: 'Already existed', error: 'Error', not_run: 'Not run',
}
const PREVIEW_LABEL: Record<Outcome, string> = {
  created: 'Will be created', exists: 'Already exists', error: 'Error', not_run: 'Not run',
}

// How long to wait when a 429 names no time: the server's own queue wait.
const DEFAULT_RETRY_SECONDS = 10
// Answers in a row that ran no row at all before giving up.
const MAX_EMPTY_ANSWERS = 3

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`
const count = (rows: { outcome: Outcome }[], outcome: Outcome) => rows.filter((r) => r.outcome === outcome).length
const seconds = (n: number) => plural(n, 'second', 'seconds')

const CONTROL = 'min-h-11'
const CHOICE = 'flex min-h-11 cursor-pointer items-center gap-2 text-sm text-fg-soft'

interface TableRow extends ImportPreviewRow {
  outcome: Outcome
}

function RowsTable({ rows, labels, filter, onFilter }: {
  rows: TableRow[]
  labels: Record<Outcome, string>
  filter: Outcome | 'all'
  onFilter: (f: Outcome | 'all') => void
}) {
  const filters: (Outcome | 'all')[] = ['all', 'created', 'exists', 'error']
  if (rows.some((r) => r.outcome === 'not_run')) filters.push('not_run')
  const names = { all: 'All', created: labels.created, exists: labels.exists, error: 'Errors', not_run: labels.not_run }
  const shown = rows.filter((r) => filter === 'all' || r.outcome === filter)
  return (
    <>
      <div role="group" aria-label="Filter rows" className="flex flex-wrap gap-2">
        {filters.map((f) => (
          <Button
            key={f}
            variant={filter === f ? 'default' : 'outline'}
            className={CONTROL}
            aria-pressed={filter === f}
            onClick={() => onFilter(f)}
          >
            {names[f]} ({f === 'all' ? rows.length : count(rows, f)})
          </Button>
        ))}
      </div>
      <div className="overflow-x-auto rounded-lg border bg-card">
        <table className="w-full text-sm">
          <caption className="sr-only">Rows of the file</caption>
          <thead className="bg-subtle text-xs uppercase text-fg-faint">
            <tr>
              {['Line', 'Email', 'Display name', 'Role', 'Result', 'Reason'].map((h) => (
                <th key={h} scope="col" className="px-4 py-3 text-left">{h}</th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y">
            {shown.map((r) => (
              <tr key={r.line}>
                <td className="px-4 py-2 text-fg-faint">{r.line}</td>
                <td className="px-4 py-2 text-fg-muted wrap-anywhere">{r.email}</td>
                <td className="px-4 py-2 text-fg wrap-anywhere">{r.display_name}</td>
                <td className="px-4 py-2 text-fg-muted">{roleName(r.role) || '—'}</td>
                <td className={`px-4 py-2 ${r.outcome === 'error' ? 'text-danger-fg' : 'text-fg'}`}>{labels[r.outcome]}</td>
                <td className="px-4 py-2 text-fg-muted">
                  {r.reason}
                  {r.replaces_deleted && <span className="block">Replaces a deleted account</span>}
                </td>
              </tr>
            ))}
            {shown.length === 0 && (
              <tr><td colSpan={6} className="px-4 py-8 text-center text-fg-faint">No rows.</td></tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  )
}

export function ImportUsersPage() {
  const qc = useQueryClient()
  const [step, setStep] = useState<Step>('choose')
  const [file, setFile] = useState<File | null>(null)
  // Changed to get an empty file box again.
  const [inputKey, setInputKey] = useState(0)
  const [defaultRole, setDefaultRole] = useState<ImportRole>('user')
  // The server's reading of the file: also where the password modes and the
  // email switch come from, so it is asked as soon as a file is chosen.
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [checking, setChecking] = useState(false)
  const [picked, setPicked] = useState<ImportMode | null>(null)
  const [notifyTicked, setNotifyTicked] = useState(false)
  const [error, setError] = useState('')
  const [filter, setFilter] = useState<Outcome | 'all'>('all')
  const [results, setResults] = useState<Map<number, ImportConfirmRow>>(new Map())
  const [waiting, setWaiting] = useState(0)
  const [stopping, setStopping] = useState(false)
  const [resent, setResent] = useState(false)
  const [notified, setNotified] = useState(false)

  // The newest check wins: a slow answer for an earlier file is dropped.
  const checkSeq = useRef(0)
  const stop = useRef(false)
  const wake = useRef<() => void>(() => {})

  const requestStop = () => {
    stop.current = true
    wake.current()
  }
  // Leaving the page stops the import after the chunk in flight.
  useEffect(() => () => requestStop(), [])

  // Each new step moves focus to its heading; the first one is left alone.
  const heading = useRef<HTMLHeadingElement>(null)
  const shownStep = useRef<Step>('choose')
  useEffect(() => {
    if (shownStep.current === step) return
    shownStep.current = step
    heading.current?.focus()
  }, [step])

  const modes = preview?.password_modes
  // The administrator's pick while it is allowed; otherwise no password where
  // single sign-on can do it, and a generated one where it cannot.
  const mode: ImportMode | null = !modes
    ? null
    : picked && modes[picked].available
      ? picked
      : modes.none.available ? 'none' : modes.generate.available ? 'generate' : null
  const emailOn = preview?.email_enabled === true
  const notify = emailOn && notifyTicked

  const rows: TableRow[] = (preview?.rows ?? []).map((row) => {
    if (step === 'preview' || row.result !== 'created') return { ...row, outcome: row.result }
    const done = results.get(row.line)
    if (!done) return { ...row, outcome: 'not_run' }
    return { ...row, outcome: done.result, reason: done.reason, replaces_deleted: done.replaces_deleted }
  })
  const toCreate = (preview?.rows ?? []).filter((r) => r.result === 'created')
  const ran = toCreate.flatMap((r) => results.get(r.line) ?? [])
  const ranCount = (result: string) => ran.filter((r) => r.result === result).length

  const check = async (f: File, role: ImportRole) => {
    const seq = ++checkSeq.current
    setChecking(true)
    setPreview(null)
    setError('')
    try {
      const data = await previewUserImport(f, role)
      if (seq !== checkSeq.current) return null
      setPreview(data)
      setChecking(false)
      return data
    } catch (err) {
      if (seq !== checkSeq.current) return null
      // No answer at all includes a file that changed on disk after it was chosen.
      setError(isAxiosError(err) && !err.response
        ? 'The file could not be sent. Choose it again.'
        : extractError(err))
      setChecking(false)
      return null
    }
  }

  const showPreview = async () => {
    if (!file || !(await check(file, defaultRole))) return
    setFilter('all')
    setStep('preview')
  }

  const pause = (secs: number) => new Promise<void>((resolve) => {
    // Stopped while the request was out: there is nothing to wait for.
    if (stop.current) return resolve()
    const timer = setTimeout(resolve, secs * 1000)
    wake.current = () => {
      clearTimeout(timer)
      resolve()
    }
  })

  // Sends the rows that have no result yet, in chunks, until there are none, the
  // administrator stops it or the server refuses. Sending a row twice is safe:
  // the second time it answers exists.
  const run = async (from: Map<number, ImportConfirmRow>) => {
    if (!preview || !mode) return
    const done = new Map(from)
    let queue = toCreate.filter((r) => !done.has(r.line))
    let retried = false
    let empty = 0
    stop.current = false
    setStopping(false)
    setError('')
    setStep('progress')

    while (queue.length > 0 && !stop.current) {
      const chunk = queue.slice(0, IMPORT_CHUNK_ROWS)
      try {
        const answered = await confirmUserImport({
          import_id: preview.import_id,
          password_mode: mode,
          notify,
          rows: chunk.map((r) => ({ line: r.line, email: r.email, display_name: r.display_name, role: r.role })),
        })
        retried = false
        for (const row of answered) done.set(row.line, row)
        setResults(new Map(done))
        if (notify && answered.length > 0) setNotified(true)
        // A chunk that spent its time answers with the rows that ran.
        queue = queue.filter((r) => !done.has(r.line))
        empty = answered.length === 0 ? empty + 1 : 0
        if (empty >= MAX_EMPTY_ANSWERS) {
          setError('The server is not getting through the rows. Try Resume in a while.')
          break
        }
      } catch (err) {
        const response = isAxiosError(err) ? err.response : undefined
        const code = extractErrorCode(err)
        if (response?.status === 429) {
          const secs = Number(response.headers['retry-after']) || DEFAULT_RETRY_SECONDS
          setWaiting(secs)
          await pause(secs)
          setWaiting(0)
          continue
        }
        // No answer, or a server fault: the chunk may or may not have landed.
        if (!response || response.status >= 500) {
          if (!retried) {
            retried = true
            setResent(true)
            continue
          }
          setError(`The import was interrupted: ${extractError(err)}`)
          break
        }
        if (code === 'email_disabled' || code === 'password_mode_unavailable') {
          if (code === 'email_disabled') setNotifyTicked(false)
          // Nothing was created yet, so the choices can simply be made again.
          if (done.size === 0) {
            setStep('choose')
            if (file && (await check(file, defaultRole))) setError(extractError(err))
            return
          }
          setError(code === 'email_disabled'
            ? 'Email was turned off, so the rest were not created. Resume creates them without emailing anyone.'
            : extractError(err))
          break
        }
        setError(extractError(err))
        break
      }
    }
    setWaiting(0)
    // The result opens on the errors, when there are any.
    const failed = preview.rows.some((r) => r.result === 'error') || [...done.values()].some((r) => r.result === 'error')
    setFilter(failed ? 'error' : 'all')
    setStep('result')
    void qc.invalidateQueries({ queryKey: ['admin', 'users'] })
  }

  const startImport = () => {
    setResults(new Map())
    setResent(false)
    setNotified(false)
    void run(new Map())
  }

  const reset = () => {
    setFile(null)
    setInputKey((k) => k + 1)
    setPreview(null)
    setPicked(null)
    setNotifyTicked(false)
    setError('')
    setStep('choose')
  }

  const download = () => {
    const csv = reportCsv(rows.map((r) => ({ ...r, result: r.outcome })))
    saveDataUrl(`data:text/csv;charset=utf-8,${encodeURIComponent(csv)}`, reportFileName(new Date()))
  }

  const notRun = count(rows, 'not_run')
  const title = step === 'result' ? (notRun > 0 ? 'Import stopped' : 'Import finished') : HEADINGS[step]
  const alert = error && <p role="alert" className="text-sm text-danger-fg wrap-anywhere">{error}</p>

  return (
    <Layout>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold text-fg">Import users</h1>
          <p className="mt-1 text-sm text-fg-faint">Create accounts from a CSV file.</p>
          <Link to="/admin/users" className="inline-flex min-h-11 items-center text-sm text-link underline">Back to users</Link>
        </div>

        <h2 ref={heading} tabIndex={-1} className="text-lg font-semibold text-fg">{title}</h2>

        {/* Kept mounted so that Back finds the chosen file still in its box. */}
        <div hidden={step !== 'choose'} className="max-w-2xl space-y-5">
          <div className="space-y-1">
            <Label htmlFor="import-file">CSV file</Label>
            <input
              key={inputKey}
              id="import-file"
              type="file"
              accept=".csv,text/csv"
              aria-describedby="import-file-help"
              className="block min-h-11 w-full text-sm text-fg-soft file:mr-3 file:min-h-11 file:rounded-md file:border file:border-input file:bg-background file:px-4 file:text-fg"
              onChange={(e) => {
                const chosen = e.target.files?.[0]
                if (!chosen) return
                setFile(chosen)
                void check(chosen, defaultRole)
              }}
            />
            <p id="import-file-help" className="text-sm text-fg-muted">
              Email, Display name, optional Role (requester or staff); header row optional. Up to 1,000 rows and 256 KiB.
            </p>
          </div>

          <div className="space-y-1">
            <Label htmlFor="import-default-role">Default role</Label>
            <Select
              id="import-default-role"
              className={`${CONTROL} w-52`}
              aria-describedby="import-default-role-help"
              value={defaultRole}
              onChange={(e) => {
                const role = e.target.value as ImportRole
                setDefaultRole(role)
                if (file) void check(file, role)
              }}
            >
              <option value="user">Requester</option>
              <option value="staff">Staff</option>
            </Select>
            <p id="import-default-role-help" className="text-sm text-fg-muted">Used when a row has no role.</p>
          </div>

          <fieldset disabled={!modes} className="space-y-1">
            <legend className="text-sm font-medium text-fg">Password</legend>
            {!modes && (
              <p className="text-sm text-fg-muted">Choose a CSV file to see the password and email options.</p>
            )}
            {MODES.map((m) => {
              const refused = modes && !modes[m.value].available
              const warn = m.value === 'generate' && preview && !emailOn && !refused
              return (
                <div key={m.value}>
                  <label className={CHOICE}>
                    <input
                      type="radio"
                      name="import-password-mode"
                      className="h-4 w-4 shrink-0"
                      checked={mode === m.value}
                      disabled={refused}
                      aria-describedby={refused || warn ? `import-mode-${m.value}-why` : undefined}
                      onChange={() => setPicked(m.value)}
                    />
                    {m.label}
                  </label>
                  {(refused || warn) && (
                    <p id={`import-mode-${m.value}-why`} className="ml-6 text-sm text-fg-muted">
                      {refused
                        ? modes[m.value].why
                        : 'Email is off, so Forgot password does not work. Nobody can sign in until email is on or an administrator resets the account.'}
                    </p>
                  )}
                </div>
              )
            })}
          </fieldset>

          <div>
            <label className={CHOICE}>
              <input
                type="checkbox"
                className="h-4 w-4 shrink-0 rounded border-border-strong"
                checked={notify}
                disabled={!emailOn}
                aria-describedby={preview && !emailOn ? 'import-notify-why' : undefined}
                onChange={(e) => setNotifyTicked(e.target.checked)}
              />
              Email each person that their account was created
            </label>
            {preview && !emailOn && (
              <p id="import-notify-why" className="ml-6 text-sm text-fg-muted">
                Sending email is off (Admin, System, Email), so nobody can be notified.
              </p>
            )}
          </div>

          {step === 'choose' && alert}
          <p role="status" className="text-sm text-fg-muted empty:hidden">{checking ? 'Reading the file…' : null}</p>
          <Button className={CONTROL} disabled={!file || checking} onClick={() => void showPreview()}>Preview</Button>
        </div>

        {step === 'preview' && preview && (
          <div className="space-y-4">
            <p role="status" className="text-sm text-fg">
              {`${plural(rows.length, 'row', 'rows')}: ${count(rows, 'created')} will be created, `
                + `${count(rows, 'exists')} already ${count(rows, 'exists') === 1 ? 'exists' : 'exist'}, `
                + `${plural(count(rows, 'error'), 'error', 'errors')}.`}
            </p>
            <RowsTable rows={rows} labels={PREVIEW_LABEL} filter={filter} onFilter={setFilter} />
            {!mode && (
              <p role="alert" className="text-sm text-danger-fg">Neither password option can be used, so nothing can be imported.</p>
            )}
            <div className="flex flex-wrap gap-2">
              <Button className={CONTROL} disabled={toCreate.length === 0 || !mode} onClick={startImport}>
                Create {plural(toCreate.length, 'account', 'accounts')}
              </Button>
              <Button variant="outline" className={CONTROL} onClick={() => setStep('choose')}>Back</Button>
            </div>
          </div>
        )}

        {step === 'progress' && (
          <div className="max-w-2xl space-y-3">
            <progress aria-label="Import progress" className="h-3 w-full" max={toCreate.length} value={ran.length} />
            <div aria-live="polite" className="space-y-1 text-sm text-fg">
              <p>
                {`Created ${ranCount('created')} of ${toCreate.length}`}
                {ran.length > ranCount('created')
                  && ` (${ranCount('exists')} already existed, ${plural(ranCount('error'), 'error', 'errors')})`}
              </p>
              {waiting > 0 && <p>The server is busy; trying again in {seconds(waiting)}.</p>}
            </div>
            <Button
              variant="outline"
              className={CONTROL}
              disabled={stopping}
              onClick={() => {
                setStopping(true)
                requestStop()
              }}
            >
              {stopping ? 'Stopping after this batch' : 'Stop after this batch'}
            </Button>
          </div>
        )}

        {step === 'result' && preview && (
          <div className="space-y-4">
            <p role="status" className="text-sm text-fg">
              {`${count(rows, 'created')} created, ${count(rows, 'exists')} already existed, `
                + plural(count(rows, 'error'), 'error', 'errors')
                + (notRun > 0 ? `, ${notRun} not run.` : '.')}
            </p>
            {alert}
            <div className="space-y-1 text-sm text-fg-muted">
              {count(rows, 'created') > 0 && (
                <p>
                  {mode === 'none'
                    ? 'They sign in with single sign-on.'
                    : notified
                      ? 'They choose a password with Forgot password on the sign-in page.'
                      : 'These people choose a password with Forgot password on the sign-in page; that needs email to be on.'}
                </p>
              )}
              {notified && <p>Each new account is being emailed.</p>}
              {resent && (
                <p>A batch had to be sent again, so some rows listed as already existing may have been created by this import.</p>
              )}
              <p>This report contains email addresses.</p>
            </div>
            <div className="flex flex-wrap gap-2">
              {notRun > 0 && <Button className={CONTROL} onClick={() => void run(results)}>Resume</Button>}
              <Button variant={notRun > 0 ? 'outline' : 'default'} className={CONTROL} onClick={download}>Download report</Button>
              <Button variant="outline" className={CONTROL} onClick={reset}>Import another file</Button>
            </div>
            <RowsTable rows={rows} labels={OUTCOME_LABEL} filter={filter} onFilter={setFilter} />
          </div>
        )}
      </div>
    </Layout>
  )
}
