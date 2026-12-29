import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'
import { listStatuses } from '@/api/admin'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { TicketLifecycleSection } from './TicketLifecycleSection'
import { TicketsSection } from './TicketsSection'

vi.mock('@/api/admin', async (orig) => ({
  ...(await orig<typeof import('@/api/admin')>()),
  listStatuses: vi.fn(),
  listGroups: vi.fn(() => Promise.resolve([])),
  listUsers: vi.fn(() => Promise.resolve([])),
  getSecurityWarnings: vi.fn(() => Promise.resolve({ insecure_secrets: [] })),
}))

afterEach(() => vi.restoreAllMocks())

const status = (name: string, kind: 'system' | 'custom', active = true) =>
  ({ id: name, name, kind, active, color: '#000', sort_order: 1, ticket_count: 0 })

// Enough of the draft for one section: values held in state, nothing saved.
function Harness({ Section, initial }: {
  Section: (p: { draft: SettingsDraft }) => React.JSX.Element
  initial: Record<string, unknown>
}) {
  const [values, setValues] = useState(initial)
  const set = (k: string, v: unknown) => setValues((old) => ({ ...old, [k]: v }))
  const draft = {
    has: (k: string) => k in values,
    str: (k: string) => (values[k] as string) ?? '',
    num: (k: string) => (values[k] as number) ?? 0,
    bool: (k: string) => values[k] === true,
    strArr: (k: string) => (values[k] as string[]) ?? [],
    setStr: set, setNum: set, setBool: set, setStrArr: set,
  } as unknown as SettingsDraft
  return <Section draft={draft} />
}

function renderSection(Section: (p: { draft: SettingsDraft }) => React.JSX.Element, initial: Record<string, unknown>) {
  vi.mocked(listStatuses).mockResolvedValue([
    status('New', 'system'), status('Open', 'custom'), status('Parked', 'custom', false),
  ])
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Harness Section={Section} initial={initial} /></QueryClientProvider>)
}

const target = () => screen.getByRole('combobox', { name: 'Reopen target status' }) as HTMLSelectElement
const chosen = () => target().selectedOptions[0].textContent

describe('the reopen target select', () => {
  it('reads New (default) when New is stored', async () => {
    renderSection(TicketLifecycleSection, { reopen_target_status_name: 'New' })
    await screen.findByRole('option', { name: 'Open' })
    expect(chosen()).toBe('New (default)')
  })

  it('shows a stored status that cannot be picked, rather than the default', async () => {
    renderSection(TicketLifecycleSection, { reopen_target_status_name: 'Parked' })
    await screen.findByRole('option', { name: 'Open' })
    expect(chosen()).toBe('Parked (not available)')
    expect(target().selectedOptions[0].disabled).toBe(true)
  })
})

describe('the tracking number prefix', () => {
  it('stays empty when the box is cleared', () => {
    renderSection(TicketsSection, { ticket_prefix: 'GHD' })
    const box = screen.getByRole('textbox', { name: 'Tracking number prefix' }) as HTMLInputElement
    fireEvent.change(box, { target: { value: '' } })
    expect(box.value).toBe('')
    expect(box.placeholder).toBe('GHD')
  })
})
