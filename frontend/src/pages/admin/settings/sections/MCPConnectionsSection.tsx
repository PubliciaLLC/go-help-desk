import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { PlusIcon, XIcon } from 'lucide-react'
import { getSettingsPolicy } from '@/api/settingsPolicy'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Section, SettingRow, StepUpLock, Toggle } from '@/pages/admin/settings/primitives'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { KIND_WORDS, SUGGESTED_ENTRIES, addEntry, classifyEntry } from '@/lib/redirectAllowList'

// Authentication -> AI assistant connections (H6): whether people may connect an
// assistant with their own account (OAuth, approved in the browser), and which
// places an app may return to.
//
// mcp_connections_enabled is off until it is saved on, so an upgrade turns
// nothing on by itself. It cannot be turned on while MCP itself is off, or while
// BASE_URL is not an address an assistant can be sent to (the server refuses
// with https_required too; this says why before the click). Turning it OFF is
// never blocked: that is the way out when BASE_URL changed under an install that
// had it on.

const KEY = 'mcp_connections_enabled'
const LIST = 'mcp_connection_redirect_hosts'

export function MCPConnectionsSection({ draft }: { draft: SettingsDraft }) {
  const { bool, has, strArr, setBool, setStrArr } = draft
  const reasonId = useId()
  const listId = useId()
  const helpId = useId()
  const [typed, setTyped] = useState('')
  const [problem, setProblem] = useState('')

  // The same read and key as the lock icons; a policy that cannot be read, or one
  // from a server that predates the field, disables nothing on a guess.
  const policy = useQuery({
    queryKey: ['admin', 'settings', 'policy'],
    queryFn: getSettingsPolicy,
    staleTime: Infinity,
    retry: false,
  })
  const baseURL = policy.data?.connections_base_url
  const mcpOn = has('mcp_enabled') ? bool('mcp_enabled') : true
  const on = bool(KEY)

  let reason = ''
  if (!mcpOn) {
    reason = 'Turn on "AI assistants may use this help desk" above first: connections are made to /mcp.'
  } else if (baseURL && !baseURL.usable) {
    reason = `This cannot be turned on: ${baseURL.reason || 'BASE_URL is not an address an assistant can be sent to.'}`
  }
  const entries = strArr(LIST)

  function add(raw: string): boolean {
    const r = addEntry(entries, raw)
    if (!r.ok) {
      setProblem(r.reason)
      return false
    }
    setProblem('')
    setStrArr(LIST, r.list)
    return true
  }

  return (
    <Section title="AI assistant connections">
      <SettingRow
        label="Let people connect AI assistants with their own account"
        settingKey={KEY}
        description="People approve each assistant in the browser. The assistant acts as them, can only use MCP, and can be disconnected from their Account page. API keys are not involved."
      >
        <Toggle
          label="Let people connect AI assistants with their own account"
          checked={on}
          // Only turning it ON waits for a reason to clear.
          disabled={!on && reason !== ''}
          describedBy={reason !== '' ? reasonId : undefined}
          onChange={(v) => setBool(KEY, v)}
        />
      </SettingRow>
      {reason !== '' && (
        <p id={reasonId} role="note" className="px-5 py-3 text-sm text-warning-fg">{reason}</p>
      )}

      <div className="space-y-3 px-5 py-4">
        <div>
          <div className="flex items-center gap-1.5 text-sm font-medium text-fg">
            Only allow apps that return to
            <StepUpLock settingKey={LIST} />
          </div>
          <p id={helpId} className="mt-0.5 text-sm text-fg-faint">
            Empty means any app. Each entry is a full callback address, an address ending in / (everything under it), a
            host name, or localhost.
          </p>
          <p className="mt-1 text-sm text-fg-faint">
            A host admits every page on it as a place to return to. Prefer the app&apos;s full callback address. A host
            admits any port; to name a port, give the full callback address.
          </p>
        </div>

        {entries.length > 0 && (
          <ul aria-label="Places an app may return to" className="divide-y rounded-md border">
            {entries.map((e) => {
              const c = classifyEntry(e)
              return (
                <li key={e} className="flex items-start justify-between gap-2 px-3 py-2">
                  <div className="min-w-0">
                    <p className="font-mono text-xs text-fg break-all">{e}</p>
                    <p className="text-xs text-fg-faint">{c.ok ? KIND_WORDS[c.kind] : 'The server may refuse this entry'}</p>
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    aria-label={`Remove ${e}`}
                    className="shrink-0 text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
                    onClick={() => setStrArr(LIST, entries.filter((x) => x !== e))}
                  >
                    <XIcon className="h-4 w-4" />
                  </Button>
                </li>
              )
            })}
          </ul>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <Input
            id={listId}
            aria-label="Add a place an app may return to"
            aria-describedby={helpId}
            className="min-w-0 flex-1 basis-56"
            placeholder="https://claude.ai/api/mcp/auth_callback"
            value={typed}
            onChange={(e) => { setTyped(e.target.value); setProblem('') }}
            onKeyDown={(e) => {
              // Enter adds, and must not submit the page.
              if (e.key === 'Enter') {
                e.preventDefault()
                if (add(typed)) setTyped('')
              }
            }}
          />
          <Button type="button" variant="outline" onClick={() => { if (add(typed)) setTyped('') }}>
            <PlusIcon className="mr-1 h-4 w-4" aria-hidden="true" />
            Add to the list
          </Button>
        </div>
        {problem !== '' && <p role="alert" className="text-sm text-danger-fg">{problem}</p>}

        <div>
          <p className="mb-1 text-xs font-medium text-fg-faint">Suggestions</p>
          <div className="flex flex-wrap gap-2">
            {SUGGESTED_ENTRIES.map((s) => (
              <Button
                key={s.entry}
                type="button"
                size="sm"
                variant="outline"
                disabled={entries.some((x) => x.toLowerCase() === s.entry.toLowerCase())}
                title={s.entry}
                onClick={() => add(s.entry)}
              >
                {s.label}
              </Button>
            ))}
          </div>
        </div>
      </div>
    </Section>
  )
}
