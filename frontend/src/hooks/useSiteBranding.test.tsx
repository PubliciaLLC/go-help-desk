import { afterEach, expect, it, vi } from 'vitest'
import { waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useSiteBranding } from './useSiteBranding'

function Probe() {
  useSiteBranding()
  return null
}

afterEach(() => vi.restoreAllMocks())

it('puts the site name in the browser tab', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { name: 'Acme Support' } } as never)
  renderWithQuery(<Probe />)
  await waitFor(() => expect(document.title).toBe('Acme Support'))
})
