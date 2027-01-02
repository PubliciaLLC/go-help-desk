import { describe, expect, it } from 'vitest'
import { connectionAuditLine, isConnectionEntity } from './connectionAudit'

// What an audit entry about a connection says, in words. The server's keys are
// allow-listed (client_name, redirect_host, scopes, connection_reason,
// connections_revoked); every value is shown as text.

describe('isConnectionEntity', () => {
  it.each([
    ['oauth_grant', 'connection_approved', true],
    ['oauth_grant', 'connection_revoked', true],
    ['oauth_connections', 'all_connections_revoked', true],
    ['user', 'connections_revoked', true],
    ['user', 'updated', false],
    ['oauth_client', 'created', false],
    ['ticket', 'connections_revoked', false],
  ])('%s / %s is %s', (entity, action, is) => {
    expect(isConnectionEntity(entity, action)).toBe(is)
  })
})

describe('connectionAuditLine', () => {
  it('an approval names the app, where it returns and what it may do', () => {
    expect(connectionAuditLine('oauth_grant', 'connection_approved', null, {
      client_name: 'Claude', redirect_host: 'claude.ai', redirect_kind: 'web', scopes: 'tickets:read,tickets:write',
    })).toBe('Claude · claude.ai · Read and write')
  })

  it('names an app on this computer without its host', () => {
    expect(connectionAuditLine('oauth_grant', 'connection_approved', null, {
      client_name: 'Inspector', redirect_host: 'localhost', redirect_kind: 'loopback', scopes: 'tickets:read',
    })).toBe('Inspector · an app on this computer · Read only')
  })

  it('a revocation reads the connection as it was, and says why', () => {
    expect(connectionAuditLine('oauth_grant', 'connection_revoked', {
      client_name: 'Claude', redirect_host: 'claude.ai', scopes: 'tickets:read', connection_reason: 'admin_app',
    }, null)).toBe('Claude · claude.ai · Read only · ended by an administrator, for everyone who held it')
  })

  it.each([
    ['owner', 'ended by its owner'],
    ['owner_sign_out', 'ended when its owner signed out everywhere'],
    ['admin', 'ended by an administrator'],
    ['client', 'revoked by the app itself'],
    ['refresh_reused', 'ended because a refresh token was used twice'],
    ['code_replayed', 'ended because an authorization code was used twice'],
    ['replaced', 'replaced by a newer connection to the same app'],
  ])('the grant reason %s', (reason, words) => {
    expect(connectionAuditLine('oauth_grant', 'connection_revoked', { connection_reason: reason }, null)).toBe(words)
  })

  it.each([
    ['role_change', 'the account’s role changed'],
    ['disabled', 'the account was disabled'],
    ['deleted', 'the account was deleted'],
    ['password_reset', 'the password was reset'],
    ['mfa_reset', 'the second factor was reset'],
    ['unlocked', 'the account was unlocked'],
    ['owner_password', 'its owner changed their password'],
    ['owner_sign_out', 'its owner signed out everywhere'],
    ['passkey_removed_by_admin', 'an administrator removed a passkey'],
    ['passkey_suspect', 'a passkey may have been copied'],
    ['factor_enrolled', 'its owner added a first second factor'],
    ['owner_factor_change', 'its owner changed a second factor and disconnected them'],
    ['admin', 'an administrator ended them'],
    ['owner', 'its owner ended them'],
  ])('a person’s connections ended because: %s', (reason, words) => {
    expect(connectionAuditLine('user', 'connections_revoked', null, { connections_revoked: 3, connection_reason: reason }))
      .toBe(`3 connections ended: ${words}`)
  })

  it('says one connection in the singular', () => {
    expect(connectionAuditLine('user', 'connections_revoked', null, { connections_revoked: 1, connection_reason: 'disabled' }))
      .toBe('1 connection ended: the account was disabled')
  })

  it('shows a reason it does not know as it is, as text', () => {
    expect(connectionAuditLine('user', 'connections_revoked', null, { connections_revoked: 2, connection_reason: '<b>x</b>' }))
      .toBe('2 connections ended: <b>x</b>')
  })

  it('the lot says how many and nothing else', () => {
    expect(connectionAuditLine('oauth_connections', 'all_connections_revoked', null, { connections_revoked: 12 })).toBe('12 connections ended')
  })

  it('is empty for an entry it has nothing to add to', () => {
    expect(connectionAuditLine('oauth_grant', 'connection_approved', null, null)).toBe('')
    expect(connectionAuditLine('ticket', 'resolved', null, { a: 1 })).toBe('')
    expect(connectionAuditLine('user', 'connections_revoked', null, { connections_revoked: 'x' })).toBe('')
  })
})
