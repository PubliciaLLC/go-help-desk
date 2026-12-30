import { api, proofsAnswered, rotationCount } from './client'
import { seg } from './seg'
import type { PasskeyAddResult, PasskeyRemoveResult } from './types'

/**
 * One registered authenticator, as GET /me/passkeys returns it.
 *
 * The credential id, public key, sign count and AAGUID are all marked
 * `json:"-"` on the server and deliberately never reach here: none of them
 * says anything to the person who owns the key. What is left is what a
 * management list can actually show.
 */
export interface Passkey {
  id: string
  name: string
  transports: string[] | null
  /** True for a key that syncs through a cloud keychain rather than living on one device. */
  backup_eligible: boolean
  backup_state: boolean
  created_at: string
  last_used_at: string | null
}

// ── The byte boundary ─────────────────────────────────────────────────────────
//
// The browser's credentials API speaks ArrayBuffer; the server speaks
// base64url inside JSON. These two functions are the entire translation, and
// they are exported so they can be tested directly — a mistake here surfaces
// only as "the ceremony was refused", because a challenge that decoded wrong
// simply doesn't match and the library declines to explain further.

/**
 * Decodes base64url to bytes.
 *
 * Only the alphabet is translated, not the padding. Go's encoder emits
 * base64url with the padding stripped, and `atob` accepts that: it implements
 * the forgiving-base64 decode, which strips any padding present and refuses
 * only a length leaving remainder 1 — never a valid base64 length. Restoring
 * the `=` first is a line that cannot be made to matter, so it is not here.
 */
export function b64urlToBytes(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/')
  const bin = atob(b64)
  const out = new Uint8Array(new ArrayBuffer(bin.length))
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

/** Encodes bytes as unpadded base64url, which is what the server will parse. */
export function bytesToB64url(buf: ArrayBuffer): string {
  const b = new Uint8Array(buf)
  let bin = ''
  for (let i = 0; i < b.length; i++) bin += String.fromCharCode(b[i])
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

/**
 * Whether a failed ceremony was the person dismissing the browser's prompt
 * rather than something going wrong.
 *
 * Every browser reports a dismissed prompt, and a prompt that timed out
 * waiting for a key, as NotAllowedError. Showing that as an error message is
 * wrong: they chose to stop.
 */
export function wasCancelled(err: unknown): boolean {
  return err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError')
}

// extractError renders a non-HTTP error with String(), which would prefix an
// ordinary Error with its class name.
class AlreadyRegistered extends Error {
  override toString() {
    return 'This device already has a passkey for this account.'
  }
}

/** Whether this browser can do WebAuthn at all. */
export function browserSupportsPasskeys(): boolean {
  return typeof window !== 'undefined' && typeof window.PublicKeyCredential !== 'undefined'
}

// The server's options, before the byte fields are decoded. Only the fields
// that hold bytes are named; everything else is handed to the browser as it
// arrived, so a server-side change to timeout or authenticatorSelection needs
// no change here.
interface DescriptorJSON {
  id: string
  type: 'public-key'
  transports?: AuthenticatorTransport[]
}
interface CreationOptionsJSON {
  publicKey: {
    challenge: string
    user: { id: string; name: string; displayName: string }
    excludeCredentials?: DescriptorJSON[]
    [k: string]: unknown
  }
}
interface RequestOptionsJSON {
  publicKey: {
    challenge: string
    allowCredentials?: DescriptorJSON[]
    [k: string]: unknown
  }
}

/**
 * The fields of an options object that hold no bytes and are forwarded
 * untouched — everything except the ones decoded by hand below.
 */
type PassThrough<T> = Omit<T, 'challenge' | 'user' | 'excludeCredentials' | 'allowCredentials'>

function decodeDescriptors(ds?: DescriptorJSON[]): PublicKeyCredentialDescriptor[] | undefined {
  return ds?.map((d) => ({ ...d, id: b64urlToBytes(d.id) }))
}

// ── Managing your own passkeys ────────────────────────────────────────────────

export async function listPasskeys(): Promise<Passkey[]> {
  const res = await api.get<Passkey[] | null>('/me/passkeys')
  // An account with no passkeys comes back as JSON null, not [].
  return res.data ?? []
}

/**
 * Registration options as the server minted them, decoded, with when they
 * arrived and the session-rotation count at that moment (see registrationUsable).
 * `proved` is true when a "Confirm it's you" proof was answered while they were
 * being fetched: the browser must then not be asked in that same gesture (#632).
 */
export interface PreparedRegistration {
  options: PublicKeyCredentialCreationOptions
  fetchedAt: number
  rotation: number
  proved: boolean
}

// The server forgets a staged challenge 5 minutes after minting it
// (challengeTTL, backend/internal/domain/webauthn/service.go). Options older
// than this are not handed to the browser, which leaves at least 2 minutes for
// the person to touch the key and for finish to land.
export const REGISTRATION_MAX_AGE_MS = 3 * 60_000

/**
 * Asks the server for registration options and decodes them. Does not touch
 * the browser, so it can run before the person has clicked anything.
 */
export async function prepareRegistration(): Promise<PreparedRegistration> {
  const proofsBefore = proofsAnswered()
  const start = await api.post<CreationOptionsJSON>('/me/passkeys/register/start')
  const { challenge, user, excludeCredentials, ...rest } = start.data.publicKey
  const options: PublicKeyCredentialCreationOptions = {
    // Everything that is not bytes is handed over as it arrived, so a
    // server-side change to timeout or authenticatorSelection needs no
    // change here.
    ...(rest as PassThrough<PublicKeyCredentialCreationOptions>),
    challenge: b64urlToBytes(challenge),
    user: { ...user, id: b64urlToBytes(user.id) },
    excludeCredentials: decodeDescriptors(excludeCredentials),
  }
  // The rotation count is read after the await on purpose: the start itself
  // rotates the session, and the interceptor has counted that by now. Read
  // before the call it would be stale by one at once. A rotation elsewhere
  // that settles inside the window is counted in too, so it is not caught here;
  // the server's finish refusal still guards that case.
  return {
    options,
    fetchedAt: Date.now(),
    rotation: rotationCount(),
    proved: proofsAnswered() !== proofsBefore,
  }
}

/**
 * Whether held options can still be answered. False once they are
 * REGISTRATION_MAX_AGE_MS old, or once any session-rotating call in this tab
 * has settled since they were fetched. That catches a key removed or added
 * here, a password change, another step-up and an authenticator enrolment,
 * each of which can replace or clear the one staged challenge.
 */
export function registrationUsable(p: PreparedRegistration, now = Date.now()): boolean {
  return now - p.fetchedAt < REGISTRATION_MAX_AGE_MS && p.rotation === rotationCount()
}

/**
 * Runs the registration ceremony and stores the result under `name`.
 *
 * With `prepared`, the browser is asked before anything is awaited, so a
 * caller in a click handler keeps the user gesture (Safari needs it). Without
 * it, the options are fetched first, as they always were. Freshness is the
 * caller's to check (registrationUsable); this does not.
 *
 * The name goes in the query string because that is where the handler reads
 * it from: the request body is the attestation, which the WebAuthn library
 * parses whole and would reject with an extra field in it.
 */
export async function addPasskey(
  name: string,
  opts: { disconnectApps?: boolean } = {},
  prepared?: PreparedRegistration,
): Promise<PasskeyAddResult> {
  const options = prepared ? prepared.options : (await prepareRegistration()).options

  const cred = (await navigator.credentials.create({ publicKey: options }).catch((err: unknown) => {
    // How a browser says the authenticator is in excludeCredentials.
    if (err instanceof DOMException && err.name === 'InvalidStateError') throw new AlreadyRegistered()
    throw err
  })) as PublicKeyCredential | null
  if (!cred) throw new Error('no passkey was created')
  const res = cred.response as AuthenticatorAttestationResponse

  // The box is sent only when ticked. Never a sessions flag: adding a factor
  // ends no session, and the server answers 400 to one.
  const apps = opts.disconnectApps ? '&disconnect_apps=true' : ''
  const done = await api.post<PasskeyAddResult>(`/me/passkeys/register/finish?name=${encodeURIComponent(name)}${apps}`, {
    id: cred.id,
    rawId: bytesToB64url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: bytesToB64url(res.clientDataJSON),
      attestationObject: bytesToB64url(res.attestationObject),
      // Not every authenticator implements it, and calling it unconditionally
      // throws — losing the credential after the person has already touched
      // their key, with nothing to show for it.
      transports: typeof res.getTransports === 'function' ? res.getTransports() : [],
    },
  })
  return done.data
}

/**
 * Removes one of the account's own passkeys. The two boxes are sent only when
 * ticked. The answer says what ended, whether this session was left needing a
 * factor (`caller_restricted`), and whether it owes a new one (the enrolment flags).
 */
export async function removePasskey(
  id: string,
  opts: { disconnectOtherSessions?: boolean; disconnectApps?: boolean } = {},
): Promise<PasskeyRemoveResult> {
  const q = new URLSearchParams()
  if (opts.disconnectOtherSessions) q.set('disconnect_other_sessions', 'true')
  if (opts.disconnectApps) q.set('disconnect_apps', 'true')
  const query = q.toString()
  const res = await api.delete<PasskeyRemoveResult>(`/me/passkeys/${seg(id)}${query ? `?${query}` : ''}`)
  return res.data
}

// ── Signing in with one ───────────────────────────────────────────────────────

/**
 * Proves the key, for a session that has already passed the password.
 *
 * This is the second factor, not a way in: the session already names the
 * account, and all this does is satisfy the gate in front of it.
 */
export async function signInWithPasskey(): Promise<void> {
  const start = await api.post<RequestOptionsJSON>('/auth/local/passkey/start')
  const { challenge, allowCredentials, ...rest } = start.data.publicKey
  const options: PublicKeyCredentialRequestOptions = {
    ...(rest as PassThrough<PublicKeyCredentialRequestOptions>),
    challenge: b64urlToBytes(challenge),
    allowCredentials: decodeDescriptors(allowCredentials),
  }

  const cred = (await navigator.credentials.get({ publicKey: options })) as PublicKeyCredential | null
  if (!cred) throw new Error('no passkey was offered')
  const res = cred.response as AuthenticatorAssertionResponse

  await api.post('/auth/local/passkey/finish', {
    id: cred.id,
    rawId: bytesToB64url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: bytesToB64url(res.clientDataJSON),
      authenticatorData: bytesToB64url(res.authenticatorData),
      signature: bytesToB64url(res.signature),
      // Null when the authenticator sent none, which is not the same claim as
      // a handle of zero length.
      userHandle: res.userHandle ? bytesToB64url(res.userHandle) : null,
    },
  })
}
