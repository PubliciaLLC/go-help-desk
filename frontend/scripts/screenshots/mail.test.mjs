// Run with: node --test frontend/scripts/screenshots/mail.test.mjs
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { verifyTokenFrom } from './mail.mjs'

const token = 'a'.repeat(64)

test('verifyTokenFrom reads the token from both link shapes', () => {
  const cases = [
    { name: 'fragment (since 56949807)', text: `Follow http://localhost:18080/verify-email#token=${token} to finish`, want: token },
    { name: 'query (links mailed before)', text: `Follow http://localhost:18080/verify-email?token=${token} to finish`, want: token },
    { name: 'too short', text: 'http://localhost:18080/verify-email#token=abc', want: null },
    { name: 'no link', text: 'hello', want: null },
  ]
  for (const c of cases) assert.equal(verifyTokenFrom(c.text), c.want, c.name)
})
