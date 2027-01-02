import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'

// With SETUP_TOKEN set the server asks for it (`token_required` on the status)
// and answers 403 setup_token_invalid without it. An Origin that is not BASE_URL
// is refused 403 origin_not_allowed, and the setup page, the first page of a new
// install, shows that message as it is.

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/api/setup', () => ({ setupAdmin: vi.fn(), getSetupStatus: vi.fn() }))

import { SetupPage } from './SetupPage'
import { setupAdmin, getSetupStatus } from '@/api/setup'

async function fillTheForm(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText('Full name'), 'Sam Admin')
  await user.type(screen.getByLabelText('Email'), 'admin@example.com')
  await user.type(screen.getByLabelText('Password'), 'correct-horse-battery')
  await user.type(screen.getByLabelText('Confirm password'), 'correct-horse-battery')
}

function refusal(status: number, code: string, message: string) {
  const err = new AxiosError('Request failed', String(status))
  err.response = { status, data: { error: { code, message } }, statusText: '', headers: {}, config: {} as never }
  return err
}

beforeEach(() => {
  vi.mocked(setupAdmin).mockResolvedValue({} as never)
  vi.mocked(getSetupStatus).mockResolvedValue({ needed: true })
})
afterEach(() => vi.clearAllMocks())

describe('the setup token', () => {
  it('is not asked for when the server does not need one', async () => {
    renderWithQuery(<SetupPage />)
    await waitFor(() => expect(getSetupStatus).toHaveBeenCalled())
    expect(screen.queryByLabelText('Setup token')).toBeNull()
  })

  it('is asked for when the server needs one, and sent as setup_token', async () => {
    vi.mocked(getSetupStatus).mockResolvedValue({ needed: true, token_required: true })
    const user = userEvent.setup()
    renderWithQuery(<SetupPage />)
    const field = (await screen.findByLabelText('Setup token')) as HTMLInputElement
    expect(field.required).toBe(true)
    expect(field.autocomplete).toBe('off')

    await fillTheForm(user)
    await user.type(field, 'from-the-environment')
    await user.click(screen.getByRole('button', { name: /create admin account/i }))
    await waitFor(() =>
      expect(setupAdmin).toHaveBeenCalledWith(
        'admin@example.com', 'Sam Admin', 'correct-horse-battery', 'General', undefined, 'from-the-environment',
      ),
    )
  })

  it('says where it comes from', async () => {
    vi.mocked(getSetupStatus).mockResolvedValue({ needed: true, token_required: true })
    renderWithQuery(<SetupPage />)
    await screen.findByLabelText('Setup token')
    expect(screen.getByText(/SETUP_TOKEN/)).toBeTruthy()
  })

  it('shows the refusal for a wrong one', async () => {
    vi.mocked(getSetupStatus).mockResolvedValue({ needed: true, token_required: true })
    vi.mocked(setupAdmin).mockRejectedValue(refusal(403, 'setup_token_invalid', 'the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with'))
    const user = userEvent.setup()
    renderWithQuery(<SetupPage />)
    await user.type(await screen.findByLabelText('Setup token'), 'nope')
    await fillTheForm(user)
    await user.click(screen.getByRole('button', { name: /create admin account/i }))
    expect((await screen.findByRole('alert')).textContent).toBe(
      'the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with',
    )
  })
})

// When the status cannot be read the page does not know whether a token is
// needed. It says so and still lets the person enter one, instead of leaving a
// server that wants it with a form that cannot answer.
describe('when the status cannot be read', () => {
  const down = () => refusal(503, 'unavailable', 'Try again in a moment.')

  it('says so, offers the token (not required) and a way to ask again', async () => {
    vi.mocked(getSetupStatus).mockRejectedValue(down())
    renderWithQuery(<SetupPage />)
    const field = (await screen.findByLabelText('Setup token')) as HTMLInputElement
    expect(field.required).toBe(false)
    expect(screen.getByText(/could not check whether this server needs a setup token/i)).toBeTruthy()

    vi.mocked(getSetupStatus).mockResolvedValue({ needed: true, token_required: true })
    await userEvent.click(screen.getByRole('button', { name: 'Check again' }))
    await waitFor(() => expect(screen.queryByText(/could not check whether/i)).toBeNull())
    expect((screen.getByLabelText('Setup token') as HTMLInputElement).required).toBe(true)
  })

  it('sends a token that was typed, and none when the field is left empty', async () => {
    vi.mocked(getSetupStatus).mockRejectedValue(down())
    const user = userEvent.setup()
    renderWithQuery(<SetupPage />)
    await user.type(await screen.findByLabelText('Setup token'), 'typed')
    await fillTheForm(user)
    await user.click(screen.getByRole('button', { name: /create admin account/i }))
    await waitFor(() =>
      expect(setupAdmin).toHaveBeenLastCalledWith('admin@example.com', 'Sam Admin', 'correct-horse-battery', 'General', undefined, 'typed'),
    )

    vi.mocked(setupAdmin).mockClear()
    await user.clear(screen.getByLabelText('Setup token'))
    await user.click(screen.getByRole('button', { name: /create admin account/i }))
    await waitFor(() => expect(setupAdmin).toHaveBeenCalledTimes(1))
    expect(vi.mocked(setupAdmin).mock.calls[0]).toHaveLength(4)
  })

  it('shows the field when setup refuses for a token the page did not ask for', async () => {
    vi.mocked(setupAdmin).mockRejectedValueOnce(refusal(403, 'setup_token_invalid', 'the setup token is missing or wrong'))
    const user = userEvent.setup()
    renderWithQuery(<SetupPage />)
    await waitFor(() => expect(getSetupStatus).toHaveBeenCalled())
    expect(screen.queryByLabelText('Setup token')).toBeNull()
    await fillTheForm(user)
    await user.click(screen.getByRole('button', { name: /create admin account/i }))
    expect((await screen.findByRole('alert')).textContent).toBe('the setup token is missing or wrong')
    expect(screen.getByLabelText('Setup token')).toBeTruthy()
  })
})

describe('origin_not_allowed', () => {
  it('is shown as the server wrote it', async () => {
    const message = 'This request came from http://localhost:5173 but this help desk is configured as https://help.example.com (BASE_URL).'
    vi.mocked(setupAdmin).mockRejectedValue(refusal(403, 'origin_not_allowed', message))
    const user = userEvent.setup()
    renderWithQuery(<SetupPage />)
    await fillTheForm(user)
    await user.click(screen.getByRole('button', { name: /create admin account/i }))
    expect((await screen.findByRole('alert')).textContent).toBe(message)
  })
})
