import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { onlineManager } from '@tanstack/react-query'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { OIDCSettingsSection } from './OIDCSettingsSection'
import { SAMLSettingsSection } from './SAMLSettingsSection'

// Offline at load the read is paused, not loading and not failed. A form drawn
// then is empty, and saving it would blank the stored configuration.

const draft = { has: () => false, bool: () => false, str: () => '', setBool: vi.fn(), setStr: vi.fn() } as unknown as SettingsDraft

afterEach(() => {
  onlineManager.setOnline(true)
  vi.restoreAllMocks()
})

describe.each([
  ['OIDC', OIDCSettingsSection, 'Save OIDC config'],
  ['SAML', SAMLSettingsSection, 'Save SAML config'],
] as const)('the %s form opened offline', (_name, Section, save) => {
  it('waits for the configuration and offers no save', () => {
    onlineManager.setOnline(false)
    vi.spyOn(api, 'get').mockResolvedValue({ data: {} })
    renderWithQuery(<Section draft={draft} />)
    expect(screen.queryByRole('button', { name: save })).toBeNull()
    expect(screen.getByText('Loading…')).toBeTruthy()
  })
})
