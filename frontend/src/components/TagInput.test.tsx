import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import * as ticketsApi from '@/api/tickets'
import { TagInput } from './TagInput'

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(ticketsApi, 'listTicketTags').mockResolvedValue([{ id: 't-1', name: 'vip' }] as never)
  vi.spyOn(ticketsApi, 'searchTags').mockResolvedValue([{ id: 't-2', name: 'printer' }] as never)
})

describe('TagInput', () => {
  it('lets a suggestion be chosen from the keyboard', async () => {
    const add = vi.spyOn(ticketsApi, 'addTicketTag').mockResolvedValue({} as never)
    renderWithQuery(<TagInput ticketId="k" />)
    await userEvent.type(screen.getByRole('textbox', { name: 'Add tag' }), 'pri')
    await screen.findByRole('button', { name: 'printer' })

    await userEvent.tab()
    expect(document.activeElement?.textContent).toBe('printer')
    await userEvent.keyboard('{Enter}')
    await waitFor(() => expect(add).toHaveBeenCalledWith('k', 'printer'))
  })

  it('says why a tag could not be removed', async () => {
    vi.spyOn(ticketsApi, 'removeTicketTag').mockRejectedValue({
      isAxiosError: true, response: { status: 500, data: { error: { message: 'no luck' } } },
    })
    renderWithQuery(<TagInput ticketId="k" />)
    await userEvent.click(await screen.findByRole('button', { name: 'Remove tag vip' }))
    expect((await screen.findByRole('alert')).textContent).toBe('no luck')
  })
})
