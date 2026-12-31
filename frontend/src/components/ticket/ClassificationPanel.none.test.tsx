import { beforeEach, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import * as ticketsApi from '@/api/tickets'
import { ClassificationPanel } from './ClassificationPanel'

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(ticketsApi, 'listPublicCategories').mockResolvedValue([{ id: 'c', name: 'Network', active: true, sort_order: 1 }] as never)
  vi.spyOn(ticketsApi, 'listPublicTypes').mockResolvedValue([{ id: 't', category_id: 'c', name: 'VPN', active: true, sort_order: 1 }] as never)
  vi.spyOn(ticketsApi, 'listPublicItems').mockResolvedValue([{ id: 'i', type_id: 't', name: 'Certificate', active: true, sort_order: 1 }] as never)
})

it('choosing Type "none" takes the Item list away, with the ticket\'s own type still set', async () => {
  renderWithQuery(<ClassificationPanel ticketId="x" categoryId="c" typeId="t" itemId="i" canEdit />)
  await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
  expect(await screen.findByRole('option', { name: 'Certificate' })).toBeTruthy()

  await userEvent.selectOptions(screen.getByLabelText('Type'), '')

  expect(screen.queryByRole('option', { name: 'Certificate' })).toBeNull()
  expect(screen.queryByLabelText('Item')).toBeNull()
})
