import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { AttachmentUpload } from './AttachmentUpload'

// The picker offers what the administrator's attachment_allowed_types says, not
// a list of its own.

const accept = (c: HTMLElement) => c.querySelector('input[type="file"]')?.getAttribute('accept')

describe('the accepted types', () => {
  it('come from the instance', () => {
    const { container } = render(<AttachmentUpload files={[]} onChange={vi.fn()} allowedTypes={['.jpeg', '.jpg', '.zip']} />)
    expect(accept(container)).toBe('.jpeg,.jpg,.zip')
    expect(container.textContent).toContain('JPEG, ZIP ·')
  })

  it('are the shipped default until the list is known', () => {
    const { container } = render(<AttachmentUpload files={[]} onChange={vi.fn()} />)
    expect(accept(container)).toBe('.pdf,.docx,.xlsx,.txt,.log,.jpg,.jpeg,.png,.bmp')
    expect(container.textContent).toContain('PDF, DOCX, XLSX, TXT, LOG, JPEG, PNG, BMP ·')
  })

  it('leave no picker when the instance takes no files', () => {
    render(<AttachmentUpload files={[]} onChange={vi.fn()} allowedTypes={[]} />)
    expect(screen.queryByRole('button', { name: 'Add files' })).toBeNull()
    expect(screen.getByText('This help desk does not accept file attachments.')).toBeTruthy()
  })
})
