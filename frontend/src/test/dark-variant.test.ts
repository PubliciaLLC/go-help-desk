/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { compile } from 'tailwindcss'
import { expect, it } from 'vitest'

// #709: `dark:` follows the class on <html>, not the operating system. Built
// with Tailwind from the line index.css declares.
it('a dark: utility applies under .dark and does not ask the media query', async () => {
  const css = readFileSync(resolve(import.meta.dirname, '../index.css'), 'utf8')
  const variant = css.split('\n').filter((l) => l.startsWith('@custom-variant dark ')).join('\n')
  const out = (await compile(`${variant}\n@tailwind utilities;`)).build(['dark:underline'])

  expect(out).toContain('.dark')
  expect(out).not.toContain('prefers-color-scheme')
})
