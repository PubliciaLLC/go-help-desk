import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { reauth } from '@/lib/reauth'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { OIDCSettingsSection } from './OIDCSettingsSection'
import { SAMLSettingsSection } from './SAMLSettingsSection'

const draft = { has: () => false, bool: () => false, str: () => '', setBool: vi.fn(), setStr: vi.fn() } as unknown as SettingsDraft

const OIDC = {
  enabled: true, issuer_url: 'https://now.test', client_id: 'cid', client_secret: '', redirect_url: '', configured: true, live: true,
  links: [{ provider: 'https://now.test', accounts: 7 }, { provider: 'https://before.test', accounts: 3 }],
}
const SAML = {
  configured: true, metadata_url: 'https://now.test/metadata', metadata_xml: '', cert_pem: '', cert_not_after: null, cert_generated: false,
  sp_metadata_url: '', sp_acs_url: '', provider: 'https://now.test',
  links: [{ provider: 'https://now.test', accounts: 7 }, { provider: 'https://before.test', accounts: 3 }],
}

function serve(over: Record<string, unknown> = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => Promise.resolve({
    data: url === '/admin/oidc' ? { ...OIDC, ...over } : url === '/admin/saml' ? { ...SAML, ...over } : {},
  })) as never)
}

afterEach(() => vi.restoreAllMocks())

describe.each([
  ['oidc', <OIDCSettingsSection draft={draft} />],
  ['saml', <SAMLSettingsSection draft={draft} />],
] as const)('accounts linked to an earlier %s provider', (protocol, form) => {
  it('lists the earlier provider only, and clears its links after a confirmation', async () => {
    serve()
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { cleared: 2, kept: ['ann@example.com'] } } as never)
    renderWithQuery(form)
    const button = await screen.findByRole('button', { name: 'Clear links to https://before.test' })
    expect(screen.queryByRole('button', { name: 'Clear links to https://now.test' })).toBeNull()

    await userEvent.click(button)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/3 accounts will be unlinked/)).toBeTruthy()
    expect(del).not.toHaveBeenCalled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Clear links' }))
    expect(await screen.findByText(/Links cleared: 2\. .*no password: ann@example\.com/)).toBeTruthy()
    expect(del).toHaveBeenCalledWith(`/admin/${protocol}/links`, { params: { provider: 'https://before.test' }, _localProof: true })
  })

  it('says why the server refused', async () => {
    serve()
    const err = new AxiosError('failed', '409')
    err.response = { status: 409, data: { error: { code: 'provider_in_use', message: 'In use.' } }, statusText: '', headers: {}, config: {} as never }
    vi.spyOn(api, 'delete').mockRejectedValue(err)
    renderWithQuery(form)
    await userEvent.click(await screen.findByRole('button', { name: 'Clear links to https://before.test' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Clear links' }))
    expect((await screen.findByRole('alert')).textContent).toBe('In use.')
  })

  it('says nothing when everybody is linked to the provider in use', async () => {
    serve({ links: [{ provider: 'https://now.test', accounts: 7 }] })
    renderWithQuery(form)
    await screen.findByText('Configured')
    expect(screen.queryByText(/earlier identity provider/)).toBeNull()
  })
})

it('offers nothing while SAML is set up but not loaded', async () => {
  serve({ provider: '' })
  renderWithQuery(<SAMLSettingsSection draft={draft} />)
  await screen.findByText('Configured')
  expect(screen.queryByText(/earlier identity provider/)).toBeNull()
})

it('OIDC: a renamed provider keeps its links only when the administrator says so', async () => {
  serve()
  const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { warning: 'Accounts linked to another identity provider: 7.' } } as never)
  renderWithQuery(<OIDCSettingsSection draft={draft} />)
  const issuer = await screen.findByDisplayValue('https://now.test')
  expect(screen.queryByRole('checkbox', { name: /under a new name/ })).toBeNull()
  await userEvent.clear(issuer)
  await userEvent.type(issuer, 'https://next.test')
  const keep = screen.getByRole('checkbox', { name: /under a new name.*7 accounts/ })
  await userEvent.click(screen.getByRole('button', { name: 'Save OIDC config' }))
  await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
  expect(put.mock.calls[0][1]).not.toHaveProperty('keep_links_from')
  expect(await screen.findByText(/another identity provider: 7/)).toBeTruthy()

  await userEvent.click(keep)
  await userEvent.click(screen.getByRole('button', { name: 'Save OIDC config' }))
  await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
  expect(put.mock.calls[1][1]).toMatchObject({ issuer_url: 'https://next.test', keep_links_from: 'https://now.test' })
  // Keeping links asks for a proof given here; an ordinary save does not.
  expect(put.mock.calls[1][2]).toEqual({ _localProof: true })
  expect(put.mock.calls[0][2]).toBeUndefined()
})

it('SAML: the same, when the metadata changes', async () => {
  serve()
  const put = vi.spyOn(api, 'put').mockResolvedValue({ data: {} } as never)
  renderWithQuery(<SAMLSettingsSection draft={draft} />)
  const url = await screen.findByDisplayValue('https://now.test/metadata')
  await userEvent.type(url, '2')
  await userEvent.click(screen.getByRole('checkbox', { name: /under a new name/ }))
  await userEvent.click(screen.getByRole('button', { name: 'Save SAML config' }))
  await waitFor(() => expect(put).toHaveBeenCalled())
  expect(put.mock.calls[0][1]).toMatchObject({ keep_links_from: 'https://now.test' })
  expect(put.mock.calls[0][2]).toEqual({ _localProof: true })
})

it('a refusal for want of a proof asks for one given here, then sends the request again', async () => {
  const ask = vi.spyOn(reauth, 'request').mockResolvedValue(true)
  const { clearSSOLinks } = await import('@/api/admin')
  let sent = 0
  const adapter = api.defaults.adapter
  api.defaults.adapter = async (config) => {
    sent++
    if (sent > 1) return { status: 200, data: { cleared: 1, kept: [] }, statusText: '', headers: {}, config }
    const err = new AxiosError('failed', '403', config)
    err.response = { status: 403, data: { error: { code: 'reauth_required', message: '' } }, statusText: '', headers: {}, config }
    throw err
  }
  try {
    expect(await clearSSOLinks('oidc', 'https://before.test')).toEqual({ cleared: 1, kept: [] })
  } finally {
    api.defaults.adapter = adapter
  }
  expect(ask).toHaveBeenCalledWith({ local: true })
  expect(sent).toBe(2)
})
