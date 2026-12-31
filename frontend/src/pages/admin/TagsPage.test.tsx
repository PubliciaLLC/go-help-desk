import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { Tag } from '@/api/types'
import { TagsPage } from './TagsPage'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin' } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

const TAG: Tag = { id: 't-1', name: 'vpn', created_at: '2026-01-01T00:00:00Z' }

// A list the writes below change, so the page has to read it again to show them.
let tags: Tag[]
const answer = { data: {}, headers: {} } as never

beforeEach(() => {
  vi.restoreAllMocks()
  tags = [TAG]
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/tags' ? tags : [], headers: {} })) as never)
})

describe('TagsPage', () => {
  it('adds a tag', async () => {
    const post = vi.spyOn(api, 'post').mockImplementation((async () => {
      tags = [...tags, { ...TAG, id: 't-2', name: 'printer' }]
      return answer
    }) as never)
    renderWithQuery(<TagsPage />)
    await screen.findByText('vpn')
    const input = screen.getByPlaceholderText(/Tag name/)
    await userEvent.type(input, ' printer ')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(await screen.findByText('printer')).toBeTruthy()
    expect(post).toHaveBeenCalledWith('/admin/tags', { name: 'printer' })
    await waitFor(() => expect((input as HTMLInputElement).value).toBe(''))
  })

  it('deactivates a tag once confirmed', async () => {
    const del = vi.spyOn(api, 'delete').mockImplementation((async () => {
      tags = [{ ...TAG, deleted_at: '2026-02-01T00:00:00Z' }]
      return answer
    }) as never)
    renderWithQuery(<TagsPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Deactivate' }))
    expect(del).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Deactivate' }))
    expect(await screen.findByText('Deactivated')).toBeTruthy()
    expect(del).toHaveBeenCalledWith('/admin/tags/t-1')
  })

  it('restores a tag', async () => {
    tags = [{ ...TAG, deleted_at: '2026-02-01T00:00:00Z' }]
    const post = vi.spyOn(api, 'post').mockImplementation((async () => {
      tags = [TAG]
      return answer
    }) as never)
    renderWithQuery(<TagsPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Restore' }))
    expect(await screen.findByText('Active')).toBeTruthy()
    expect(post).toHaveBeenCalledWith('/admin/tags/t-1/restore')
  })
})
