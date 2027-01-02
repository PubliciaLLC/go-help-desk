import { describe, expect, it, vi, beforeEach } from 'vitest'
import { api } from './client'
import { AxiosError, AxiosHeaders } from 'axios'
import {
  saveSAMLConfig, uploadLogo, addGroupScope, createSLAPolicy, updateSLAPolicy,
  deleteGroup, deleteOAuthClient, deleteAPIKey, deleteCategory, deleteType, deleteItem,
  deleteCategoryAssignment, deleteTypeAssignment, deleteItemAssignment, removeGroupScope, updateSettings,
  listUsers, listUsersPage, listAllUsers,
  emailTemplateProblems, getEmailTemplate, previewEmailTemplate, revertEmailTemplate, saveEmailTemplate, testEmailTemplate,
} from './admin'

// admin.ts is 557 lines and almost all of it is one-line wrappers, which are
// deliberately not tested — see the note in tickets.test.ts. Covered here is
// the handful of places it does something that can be wrong on its own:
// a null guard, a multipart body built by hand, and two payloads where an
// optional field being absent means something different from being empty.

beforeEach(() => {
  vi.restoreAllMocks()
})

describe('updateSettings', () => {
  // PATCH /admin/settings answers 204 with no body, or 200 {"warning"} (#420).
  it('hands back the warning when there is one, and nothing when the body is empty', async () => {
    const patch = vi.spyOn(api, 'patch')
    patch.mockResolvedValueOnce({ data: { warning: 'JIRA sync will see no tickets.' } })
    expect(await updateSettings({ ticket_scope_enforced: true })).toEqual({ warning: 'JIRA sync will see no tickets.' })

    patch.mockResolvedValueOnce({ data: undefined })
    expect((await updateSettings({ site_name: 'x' })).warning).toBeUndefined()
  })
})

describe('saveSAMLConfig', () => {
  // The caller reads `result.warning` to show "saved, but the certificate
  // expires soon". The endpoint answers 204 with no body when there is nothing
  // to warn about, so res.data is undefined and the guard is what stops the
  // admin page throwing on a successful save.
  it('returns an object when the server sends no body', async () => {
    vi.spyOn(api, 'put').mockResolvedValue({ data: undefined })

    const res = await saveSAMLConfig({ metadata_url: 'https://idp/meta', cert_pem: 'c', key_pem: 'k' })
    expect(res).toEqual({})
    expect(res.warning).toBeUndefined()
  })

  it('passes a warning through when there is one', async () => {
    vi.spyOn(api, 'put').mockResolvedValue({ data: { warning: 'certificate expires in 5 days' } })

    const res = await saveSAMLConfig({ metadata_url: 'https://idp/meta', cert_pem: 'c', key_pem: 'k' })
    expect(res.warning).toBe('certificate expires in 5 days')
  })
})

describe('uploadLogo', () => {
  // The field name and the content type are both load-bearing and neither is
  // type-checked. A wrong field name is rejected by the server as "no file
  // uploaded" on an upload that plainly contained a file.
  it('sends the file as multipart under the field name the server reads', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { url: '/uploads/logo.png' } })
    const file = new File(['bytes'], 'logo.png', { type: 'image/png' })

    await uploadLogo(file)

    const [path, body, config] = post.mock.calls[0]
    expect(path).toBe('/admin/settings/logo')
    expect(body).toBeInstanceOf(FormData)
    expect((body as FormData).get('logo')).toBe(file)
    expect(config).toMatchObject({ headers: { 'Content-Type': 'multipart/form-data' } })
  })

  it('returns the URL the server assigned rather than a local one', async () => {
    vi.spyOn(api, 'post').mockResolvedValue({ data: { url: '/uploads/abc123.png' } })
    await expect(uploadLogo(new File([''], 'l.png'))).resolves.toEqual({ url: '/uploads/abc123.png' })
  })
})

describe('payloads where absent and empty differ', () => {
  // A scope with no type_id is category-level and covers every type beneath it
  // (see group_scopes in DESIGN.md). Sending type_id: "" instead of omitting it
  // would be a different, narrower scope — or a foreign-key error.
  it('omits type_id for a category-level scope rather than sending an empty string', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined })
    await addGroupScope('g1', { category_id: 'c1' })

    const [, body] = post.mock.calls[0]
    expect(body).toEqual({ category_id: 'c1' })
    expect('type_id' in (body as object)).toBe(false)
  })

  // clear_category is how the UI removes a policy's category, because omitting
  // category_id means "leave it alone". The two must not collapse.
  it('keeps clear_category distinct from omitting category_id', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    await updateSLAPolicy('p1', { clear_category: true })

    const [, body] = patch.mock.calls[0]
    expect(body).toEqual({ clear_category: true })
  })

  // A policy with no priority is the catch-all tier, and clear_priority is the
  // only way to widen an existing policy back to it — priority: null and an
  // absent priority are the same nil pointer on the server.
  it('keeps clear_priority distinct from omitting priority', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    await updateSLAPolicy('p1', { name: 'Catch-all', clear_priority: true })

    const [, body] = patch.mock.calls[0]
    expect(body).toEqual({ name: 'Catch-all', clear_priority: true })
    expect('priority' in (body as object)).toBe(false)
  })

  // Sending priority: "" instead of omitting it is a 400: the server validates
  // a supplied priority, and "" is not one of the four.
  it('omits priority entirely for a catch-all policy', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await createSLAPolicy({ name: 'Catch-all', response_target_min: 60, resolution_target_min: 480 })

    const [, body] = post.mock.calls[0]
    expect('priority' in (body as object)).toBe(false)
  })
})

// Deleting something that is already gone answers 404 not_found (#418). That
// is the outcome the caller asked for, so these resolve; every other failure,
// including the router's no_such_route 404 for a route that does not exist, still
// rejects so the page can say what went wrong.
describe('deletes treat a not_found 404 as already gone', () => {
  function failure(status: number, data: unknown) {
    const headers = new AxiosHeaders()
    return new AxiosError('Request failed', 'ERR_BAD_REQUEST', { headers } as never, null, {
      status, statusText: 'x', headers, config: { headers } as never, data,
    } as never)
  }
  const envelope = (code: string) => ({ error: { code, message: 'm' } })

  const calls: Record<string, { url: string; call: () => Promise<void> }> = {
    deleteGroup: { url: '/admin/groups/g', call: () => deleteGroup('g') },
    deleteOAuthClient: { url: '/admin/oauth-clients/o', call: () => deleteOAuthClient('o') },
    deleteAPIKey: { url: '/admin/api-keys/k', call: () => deleteAPIKey('k') },
    deleteCategory: { url: '/admin/categories/c', call: () => deleteCategory('c') },
    deleteType: { url: '/admin/categories/c/types/t', call: () => deleteType('c', 't') },
    deleteItem: { url: '/admin/categories/c/types/t/items/i', call: () => deleteItem('c', 't', 'i') },
    deleteCategoryAssignment: { url: '/admin/categories/c/fields/a', call: () => deleteCategoryAssignment('c', 'a') },
    deleteTypeAssignment: { url: '/admin/categories/c/types/t/fields/a', call: () => deleteTypeAssignment('c', 't', 'a') },
    deleteItemAssignment: { url: '/admin/categories/c/types/t/items/i/fields/a', call: () => deleteItemAssignment('c', 't', 'i', 'a') },
    removeGroupScope: { url: '/admin/groups/g/scopes', call: () => removeGroupScope('g', { category_id: 'c' }) },
  }

  for (const [name, { url, call }] of Object.entries(calls)) {
    it(`${name}: resolves on 404 not_found, rejects on anything else`, async () => {
      const del = vi.spyOn(api, 'delete')

      del.mockRejectedValueOnce(failure(404, envelope('not_found')))
      await expect(call()).resolves.toBeUndefined()
      expect(del.mock.calls[0][0]).toBe(url)

      // The router's answer for a path that is not a route: the envelope with
      // its own code, which must not read as "already gone".
      del.mockRejectedValueOnce(failure(404, { error: { code: 'no_such_route', message: 'no such route' } }))
      await expect(call()).rejects.toMatchObject({ response: { status: 404 } })

      // A 404 that is not the not_found code is not "already gone" either.
      del.mockRejectedValueOnce(failure(404, envelope('something_else')))
      await expect(call()).rejects.toMatchObject({ response: { status: 404 } })

      del.mockRejectedValueOnce(failure(409, envelope('category_in_use')))
      await expect(call()).rejects.toMatchObject({ response: { status: 409 } })

      del.mockRejectedValueOnce(failure(500, envelope('internal_error')))
      await expect(call()).rejects.toMatchObject({ response: { status: 500 } })
    })
  }
})

// #158: a template's name is a path segment, and the reserved header and footer
// start with an underscore. The wrappers send exactly what the server routes on.
describe('email template calls', () => {
  it('address one template by name, escaped, with the verbs the API routes', async () => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const ok = { data: {} } as any
    const get = vi.spyOn(api, 'get').mockResolvedValue(ok)
    const put = vi.spyOn(api, 'put').mockResolvedValue(ok)
    const post = vi.spyOn(api, 'post').mockResolvedValue(ok)
    const del = vi.spyOn(api, 'delete').mockResolvedValue(ok)
    const draft = { subject: 's', body: 'b' }

    await getEmailTemplate('_header')
    await saveEmailTemplate('ticket_created', draft)
    await previewEmailTemplate('ticket_created', draft)
    await testEmailTemplate('ticket_created', draft)
    await revertEmailTemplate('a/b')

    expect(get).toHaveBeenCalledWith('/admin/email-templates/_header')
    expect(put).toHaveBeenCalledWith('/admin/email-templates/ticket_created', draft)
    expect(post).toHaveBeenCalledWith('/admin/email-templates/ticket_created/preview', draft)
    expect(post).toHaveBeenCalledWith('/admin/email-templates/ticket_created/test', draft)
    expect(del).toHaveBeenCalledWith('/admin/email-templates/a%2Fb')
  })
})

describe('emailTemplateProblems', () => {
  const refusal = (data: unknown) => ({ response: { data } })

  it('reads the per-field problems out of a 400 invalid_template', () => {
    const errors = [{ field: 'body', line: 2, col: 5, message: 'no' }]
    expect(emailTemplateProblems(refusal({ error: { code: 'invalid_template', errors } }))).toEqual(errors)
  })

  it('is empty for any other error, so a network failure is not shown as a template problem', () => {
    expect(emailTemplateProblems(refusal({ error: { code: 'internal_error', errors: [{ field: 'body' }] } }))).toEqual([])
    expect(emailTemplateProblems(new Error('network'))).toEqual([])
    expect(emailTemplateProblems(refusal({ error: { code: 'invalid_template' } }))).toEqual([])
    expect(emailTemplateProblems(undefined)).toEqual([])
  })
})

// GET /admin/users without `page` is page 1 of 50 (C-14). Every caller that
// wants more says so, or pages.
describe('the admin user list', () => {
  it('listUsers asks for the first 200 by name, not by the old limit and offset', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [] })
    await listUsers()
    expect(get).toHaveBeenCalledWith('/admin/users', { params: { page: 1, per_page: 200 } })
  })

  it('listUsersPage sends the filters it was given and the page size it was given', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '0' } })
    await listUsersPage(3, { q: 'ann', role: 'staff', serviceAccount: false, perPage: 200 })
    expect(get).toHaveBeenCalledWith('/admin/users', {
      params: { page: 3, per_page: 200, q: 'ann', role: 'staff', service_account: false },
    })
  })

  // #877: disabled=false is only enabled accounts, true only disabled ones. The
  // parameter is sent only when given, so every other caller is unchanged.
  it('listUsersPage sends disabled only when it is given', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '0' } })
    await listUsersPage(1, { disabled: false })
    expect(get).toHaveBeenLastCalledWith('/admin/users', { params: { page: 1, per_page: 50, disabled: false } })
    await listUsersPage(1, { disabled: true, perPage: 1 })
    expect(get).toHaveBeenLastCalledWith('/admin/users', { params: { page: 1, per_page: 1, disabled: true } })
    await listUsersPage(1, {})
    expect(get).toHaveBeenLastCalledWith('/admin/users', { params: { page: 1, per_page: 50 } })
  })

  // A list that has to be complete (the add-member picker) must not stop at the
  // first page: it reads pages until it has the total.
  it('listAllUsers reads every page until it has the total', async () => {
    const row = (id: string) => ({ id })
    const get = vi.spyOn(api, 'get').mockImplementation(((_url: string, cfg: { params: { page: number } }) =>
      Promise.resolve(
        cfg.params.page === 1
          ? { data: [row('a'), row('b')], headers: { 'x-total-count': '3' } }
          : { data: [row('c')], headers: { 'x-total-count': '3' } },
      )) as never)
    const all = await listAllUsers({ role: 'staff' })
    expect(all.map((u) => u.id)).toEqual(['a', 'b', 'c'])
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('listAllUsers stops on an empty page even if the total was wrong', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '9' } })
    expect(await listAllUsers()).toEqual([])
    expect(get).toHaveBeenCalledTimes(1)
  })
})
