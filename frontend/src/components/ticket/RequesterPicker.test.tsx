import { describe, expect, it, vi, beforeEach } from 'vitest'
import { useState } from 'react'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import * as ticketsApi from '@/api/tickets'
import { RequesterPicker } from './RequesterPicker'
import { ME, type Requester } from './requester'

// The page-level behaviour (what a submit sends) is in
// pages/new-ticket-requester.test.tsx. This is the control on its own.

const ADA = { id: 'u-ada', display_name: 'Ada Lovelace', email: 'ada@example.com' }

function Harness({ onChange, purpose }: { onChange?: (r: Requester) => void; purpose?: 'file' | 'change' }) {
  const [value, setValue] = useState<Requester>(ME)
  return (
    <RequesterPicker
      value={value}
      purpose={purpose}
      onChange={(r) => {
        setValue(r)
        onChange?.(r)
      }}
    />
  )
}

let lookup: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  vi.restoreAllMocks()
  lookup = vi.spyOn(ticketsApi, 'lookupRequesters').mockResolvedValue([ADA])
})

describe('RequesterPicker', () => {
  it('offers Me, Another user and Email address as one group, Me chosen', () => {
    renderWithQuery(<Harness />)

    const group = screen.getByRole('group', { name: 'Requester' })
    expect(group).toBeTruthy()
    expect((screen.getByRole('radio', { name: 'Me' }) as HTMLInputElement).checked).toBe(true)
    expect(screen.getByRole('radio', { name: 'Another user' })).toBeTruthy()
    expect(screen.getByRole('radio', { name: 'Email address' })).toBeTruthy()
    expect(screen.queryByLabelText('Search users')).toBeNull()
    expect(screen.queryByLabelText('Requester email')).toBeNull()
  })

  it('says so when nobody matches, and offers nothing to pick', async () => {
    lookup.mockResolvedValue([])
    const user = userEvent.setup()
    renderWithQuery(<Harness />)

    await user.click(screen.getByRole('radio', { name: 'Another user' }))
    await user.type(screen.getByLabelText('Search users'), 'zzz')

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('No users match.'))
    expect(screen.queryByRole('list', { name: 'Matching users' })).toBeNull()
  })

  it('lists matches with their address, and Change goes back to searching', async () => {
    const onChange = vi.fn()
    const user = userEvent.setup()
    renderWithQuery(<Harness onChange={onChange} />)

    await user.click(screen.getByRole('radio', { name: 'Another user' }))
    await user.type(screen.getByLabelText('Search users'), 'ada')
    const list = await screen.findByRole('list', { name: 'Matching users' })
    expect(list.textContent).toContain('ada@example.com')

    await user.click(screen.getByRole('button', { name: /ada lovelace/i }))
    expect(onChange).toHaveBeenLastCalledWith({ mode: 'user', picked: ADA })
    expect(screen.queryByLabelText('Search users')).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Change' }))
    expect(onChange).toHaveBeenLastCalledWith({ mode: 'user', picked: null })
    expect((screen.getByLabelText('Search users') as HTMLInputElement).value).toBe('')
  })

  it('asks for a name and an optional phone number beside a typed address', async () => {
    const onChange = vi.fn()
    const user = userEvent.setup()
    renderWithQuery(<Harness onChange={onChange} />)

    await user.click(screen.getByRole('radio', { name: 'Email address' }))
    expect(screen.getByLabelText('Requester name (required)')).toBeTruthy()
    expect(screen.getByLabelText('Requester phone (optional)')).toBeTruthy()

    await user.type(screen.getByLabelText('Requester name (required)'), 'Ada')
    expect(onChange).toHaveBeenLastCalledWith({ mode: 'email', email: '', name: 'Ada', phone: '' })
  })

  it('counts the two-character minimum in characters, as the server does: one emoji is one', async () => {
    const user = userEvent.setup()
    renderWithQuery(<Harness />)

    await user.click(screen.getByRole('radio', { name: 'Another user' }))
    await user.type(screen.getByLabelText('Search users'), '\u{1F600}')
    await new Promise((r) => setTimeout(r, 450)) // past the debounce
    expect(lookup).not.toHaveBeenCalled()

    await user.type(screen.getByLabelText('Search users'), 'a')
    await waitFor(() => expect(lookup).toHaveBeenCalledWith('\u{1F600}a'))
  })

  // #857: the same control changes an existing ticket's requester. Only the
  // words change; the ids and the radio group stay as the page expects them.
  it('says "New requester" for a picked user when purpose is change', async () => {
    const user = userEvent.setup()
    renderWithQuery(<Harness purpose="change" />)

    await user.click(screen.getByRole('radio', { name: 'Another user' }))
    await user.type(screen.getByLabelText('Search users'), 'ada')
    await user.click(await screen.findByRole('button', { name: /ada lovelace/i }))

    expect(screen.getByText(/New requester:/).textContent).toContain('Ada Lovelace')
    expect(screen.getByText(/New requester:/).textContent).toContain('ada@example.com')
    expect(screen.queryByText(/Filing for/)).toBeNull()
  })

  // The full hint sentences, as text. JSX joins the wrapped lines with one space.
  const FILE_HINT =
    'If this address has an account the ticket is filed for that account, and the name and phone are not used. ' +
    'Otherwise it is filed as a guest ticket, and they are emailed a link to follow it. ' +
    'While email is not set up no link is mailed, and they cannot open the ticket themselves until email is set up and guest submission is on.'
  const CHANGE_HINT =
    'If this address has an account, the ticket moves to that account and the name and phone are not used. ' +
    'Otherwise it becomes a guest ticket for this address.'

  const hintText = () => screen.getByText(/^If this address has an account/).textContent

  it('keeps the whole filing hint sentence by default (the New Ticket page)', async () => {
    const user = userEvent.setup()
    renderWithQuery(<Harness />)
    await user.click(screen.getByRole('radio', { name: 'Email address' }))
    expect(hintText()).toBe(FILE_HINT)
  })

  it('says what an address does, in full, when purpose is change', async () => {
    const user = userEvent.setup()
    renderWithQuery(<Harness purpose="change" />)
    await user.click(screen.getByRole('radio', { name: 'Email address' }))
    expect(hintText()).toBe(CHANGE_HINT)
  })
})
