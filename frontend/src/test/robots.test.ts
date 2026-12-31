/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { expect, it } from 'vitest'

// public/ is copied into the build as it is, so this is what is served.
it('robots.txt disallows everything, for every crawler', () => {
  const robots = readFileSync(resolve(import.meta.dirname, '../../public/robots.txt'), 'utf8')
  expect(robots.trim()).toBe('User-agent: *\nDisallow: /')
})
