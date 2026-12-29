import { describe, expect, it } from 'vitest'
import source from './router.tsx?raw'

// Administrators, reports and the upgrade wizard are a small share of visits:
// their code must not be in what every visitor downloads. A static import
// anywhere in the router would put it back.
describe('pages loaded on demand', () => {
  it.each(['@/pages/admin/', '@/pages/ReportsPage', '@/pages/AfterUpgradePage'])('%s is not imported statically', (path) => {
    expect(source).not.toContain(`from '${path}`)
  })
})
