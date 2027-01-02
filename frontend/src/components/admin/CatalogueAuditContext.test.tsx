import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { CatalogueAuditContext } from './CatalogueAuditContext'

describe('CatalogueAuditContext', () => {
  it('names the path of an archived category, type or item', () => {
    for (const entityType of ['category', 'type', 'item']) {
      const { unmount } = render(
        <CatalogueAuditContext
          entityType={entityType}
          before={{ cti_path: 'Hardware › Laptop', active: true }}
          after={{ cti_path: 'Hardware › Laptop', active: false }}
        />,
      )
      expect(screen.getByText('Hardware › Laptop')).toBeTruthy()
      unmount()
    }
  })

  it('names a group by its name, and takes the after side over the before', () => {
    render(
      <CatalogueAuditContext
        entityType="group"
        before={{ group_name: 'Old name', active: true }}
        after={{ group_name: 'New name', active: false }}
      />,
    )
    expect(screen.getByText('New name')).toBeTruthy()
    expect(screen.queryByText('Old name')).toBeNull()
  })

  it('names a deleted node from its before side alone', () => {
    render(<CatalogueAuditContext entityType="item" before={{ cti_path: 'Hardware › Laptop › Dell', active: true }} after={null} />)
    expect(screen.getByText('Hardware › Laptop › Dell')).toBeTruthy()
  })

  it('renders nothing for another entity type, or without the key', () => {
    const { container, unmount } = render(
      <CatalogueAuditContext entityType="category" before={{ field_name: 'x' }} after={{ field_name: 'x' }} />,
    )
    expect(container.textContent).toBe('')
    unmount()
    const other = render(<CatalogueAuditContext entityType="webhook" before={{ cti_path: 'a' }} after={{ cti_path: 'a' }} />)
    expect(other.container.textContent).toBe('')
  })

  it('shows a name as text, never as markup', () => {
    const { container } = render(
      <CatalogueAuditContext entityType="group" before={{ group_name: '<b>bold</b>' }} after={{ group_name: '<b>bold</b>' }} />,
    )
    expect(container.querySelector('b')).toBeNull()
    expect(screen.getByText('<b>bold</b>')).toBeTruthy()
  })
})
