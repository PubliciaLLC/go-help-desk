import { describe, expect, it } from 'vitest'

// docs/DESIGN.md: "Every link to an attachment downloads it. No inline
// rendering of any attachment, images included: no lightbox, no thumbnail, no
// <img> pointing at the download route, no PDF viewer."
//
// The server does most of the work. It refuses a request for an attachment
// whose Sec-Fetch-Dest says the browser is going to render the response — see
// handler_attachments.go and its test — which covers every direct subresource
// load: <img src>, a CSS url(), <iframe>, <embed>. Page script cannot forge
// that header, so an earlier version of this file, which was the only thing
// standing between an <img> and a rendered attachment, no longer has to be.
//
// It does not cover everything, and this is the part worth being precise
// about. Script can fetch the bytes itself — Sec-Fetch-Dest: empty, which has
// to be allowed or downloading breaks — and then render them with no further
// request. Nothing on the server can tell that apart from a download. A
// preview written that way is caught by nothing except somebody noticing.
//
// So these tests are worth keeping and are not a wall. They catch the obvious
// shapes at review time rather than at runtime, and they say out loud what
// the design is. What text matching CAN do: list every JSX element in this
// frontend that renders remote content, and every place an attachment URL is
// spelled out. What it CANNOT do: follow a value between files, see a URL
// assembled from pieces, or see an element built by a function call. Three
// rounds of adversarial review got past earlier versions twelve different
// ways, so treat a green run as "nobody did the obvious thing", not as
// proof.
//
// A note on <iframe>, since an earlier version of this comment got it wrong:
// an iframe load is a navigation, and browsers do honour
// Content-Disposition: attachment on a navigation — that is the old
// hidden-iframe download trick. <img> and CSS url() are the ones that render
// regardless, because a subresource fetch ignores the disposition entirely.

// Source files as text. import.meta.glob is Vite's, so this needs no Node
// types — which is not a stylistic preference: importing node:fs here broke
// `tsc -b`, and therefore the production build, while `vitest` stayed green.
const modules = import.meta.glob('/src/**/*.{ts,tsx}', {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

const files = Object.entries(modules)
  .filter(([path]) => !/\.test\.tsx?$/.test(path))
  .map(([path, source]) => ({ path: path.replace(/^\//, ''), source }))

// The 1-based line a character offset falls on, for a message someone can
// click.
function lineAt(source: string, offset: number): number {
  return source.slice(0, offset).split('\n').length
}

// Where the URL builder is called, by character position. Import lines are
// skipped — naming it is not calling it — and an alias counts, because
// `import { attachmentDownloadUrl as dl }` is a rename, not a loophole.
function callSites(source: string): number[] {
  const names = ['attachmentDownloadUrl']
  const alias = source.match(/attachmentDownloadUrl\s+as\s+(\w+)/)
  if (alias) names.push(alias[1])

  const sites: number[] = []
  for (const name of names) {
    const re = new RegExp(`\\b${name}\\s*\\(`, 'g')
    for (const m of source.matchAll(re)) {
      const lineStart = source.lastIndexOf('\n', m.index) + 1
      const lineEnd = source.indexOf('\n', m.index)
      const line = source.slice(lineStart, lineEnd === -1 ? undefined : lineEnd)
      if (/^\s*(import|export)\b/.test(line)) continue
      sites.push(m.index)
    }
  }
  return sites
}

// A download attribute, not the word "download" anywhere in the element. A
// className of "download-link" was passing this.
function hasDownloadAttribute(element: string): boolean {
  return /[\s{]download(\s|=|\/|>|$)/.test(element)
}

describe('attachments are never rendered inline', () => {
  // Every file in the frontend allowed to render remote content, and how many
  // such elements it may hold. Deliberately a list and not a rule: the point
  // is that adding one is a decision someone makes on purpose, in review,
  // rather than something that slips in.
  //
  // Counted per file rather than pinned to a line number, which is how the
  // first version worked. That version went stale the moment an unrelated edit
  // above a renderer shifted it down — a false failure that teaches people to
  // "fix" the list without reading it, which is exactly how a guard stops
  // guarding. A count still fails on a new renderer, and survives the file
  // being reordered.
  //
  // BrandLogo.tsx and the Identity settings section are the instance logo (the
  // section moved out of SettingsPage.tsx in #674, same renderer): an
  // admin-uploaded image served from its own route under a policy that blocks
  // scripts (see logoCSP in security_headers.go). MFAEnrollForm.tsx is the
  // TOTP enrolment QR code, a data: URL the server generates during MFA
  // setup — not an upload at all. It was LoginPage.tsx's until #369 moved the
  // compelled-enrolment form into a component, so the signup verification
  // page could use it too; LoginPage renders no <img> of its own now.
  //
  // Since #296, BrandLogo is mounted three times at once (permanent sidebar,
  // mobile top bar, drawer) — but it is one <img>, in one file, used three
  // times, not three renderers to keep in sync. Layout.tsx itself renders no
  // <img> of its own any more, which is the reason it is off this list.
  //
  // AccountPage.tsx is the same enrolment QR as MFAEnrollForm's, now that setting
  // up an authenticator app is something you can choose to do rather than
  // only something you are forced through at sign-in. Same source, same
  // reason: the server generates the data: URL from the secret it just
  // minted, and no part of it comes from an upload or from another user.
  const allowedRenderers: Record<string, number> = {
    'src/components/BrandLogo.tsx': 1,
    'src/components/MFAEnrollForm.tsx': 1,
    'src/pages/AccountPage.tsx': 1,
    'src/pages/admin/settings/sections/IdentitySection.tsx': 1,
    // #708: the previews of the instance icon. Not an attachment: an
    // administrator-uploaded image the server has decoded and re-encoded as
    // PNG (the bytes served are never the upload's), from its own route under
    // the same script-blocking policy as the logo (logoCSP). One <img>, in a
    // loop over the seven generated files.
    'src/pages/admin/settings/sections/IconSection.tsx': 1,
    // #158, moved from EmailTemplatesPage.tsx by #674: the email template
    // editor's HTML preview. Not an attachment: it is
    // markup an administrator typed, returned by the preview endpoint, shown in
    // an <iframe sandbox=""> (no scripts, opaque origin) under a CSP meta that
    // allows no remote loads. EmailTemplatesTab.preview-safety.test.ts pins
    // that it is the only frame and that the sandbox stays empty.
    'src/pages/admin/settings/EmailTemplatesTab.tsx': 1,
    // #443: not a renderer. This is the `new URL(value)` that parses a link's
    // target in safeUrl, which the regex above reads as a CSS url(). Markdown
    // images are never loaded: the pipeline turns each into a link (see
    // TicketText.xss.test.tsx), and nothing else in the file renders anything.
    'src/lib/markdownAllowList.ts': 1,
    // H6: not renderers either. Each is a `new URL(value)` that parses an
    // address to check it, which the regex above reads as a CSS url(). The
    // return path after a sign-in must stay on this origin (lib/returnTo.ts),
    // and an address the consent page is told to open must be http or https
    // (pages/ConnectPage.tsx). Neither loads anything.
    'src/lib/returnTo.ts': 1,
    'src/pages/ConnectPage.tsx': 1,
  }

  it('renders nothing that is not on the list', () => {
    // JSX allows whitespace and a newline between "<" and the tag name, and a
    // component can be built without JSX at all, so normalise and look for the
    // other spellings too. createElement('img', …) renders just as well as
    // <img>, and so does an innerHTML string or a CSS url().
    const renderer =
      /<\s*(img|image|object|embed|iframe|frame|video|audio|source|track)\b|createElement\s*\(\s*['"`](img|image|object|embed|iframe|frame|video|audio|source|track)['"`]|dangerouslySetInnerHTML|\burl\s*\(/i

    const found: Record<string, string[]> = {}
    for (const { path, source } of files) {
      const hits = [...source.matchAll(new RegExp(renderer.source, 'gi'))].map(
        (m) => `${path}:${lineAt(source, m.index)}`,
      )
      if (hits.length) found[path] = hits
    }

    for (const [path, hits] of Object.entries(found)) {
      expect(
        hits.length,
        `${path} renders remote content in ${hits.length} place(s), expected ${
          allowedRenderers[path] ?? 0
        }. If one of these renders an attachment it contradicts docs/DESIGN.md ` +
          `and is stored XSS against staff sessions. If not, update ` +
          `allowedRenderers with the reason.\n  ${hits.join('\n  ')}`,
      ).toBe(allowedRenderers[path] ?? 0)
    }

    // The other direction: a file that stops rendering anything leaves the
    // list stale, and a stale list quietly stops guarding.
    const gone = Object.keys(allowedRenderers).filter((p) => !found[p])
    expect(gone, 'allowedRenderers is out of date — these render nothing now').toEqual([])
  })

  // Anything that addresses an attachment has to go through one function, or
  // the checks below only cover the paths that happen to use it. Matched on
  // the URL text in any form — a template literal, a concatenation, a plain
  // string — because the way the URL is spelled is not the point.
  it('has exactly one way to build an attachment URL', () => {
    // Matched on the path text in any spelling — template literal,
    // concatenation, a plain string, with or without the trailing slash —
    // because how the URL is written is not the point. The trailing slash
    // used to be required, which let ['…/attachments', id].join('/') past.
    // /admin/settings/attachments (#674) is the File Attachments settings page,
    // an address in the router and the sidebar, not an attachment URL.
    const spelled = files.filter(({ source }) =>
      /['"`][^'"`]*(?<!\/admin\/settings)\/attachments\b/.test(source),
    )
    const builders = spelled.map(({ path }) => path).filter((p) => p !== 'src/api/guest.ts')
    expect(builders).toEqual(['src/api/tickets.ts'])

    // guest.ts (#445) may spell the path exactly once, as the guest UPLOAD:
    // a POST the page makes with axios, never a URL it renders or links (the
    // guest read has no attachment list). Every occurrence of the path text
    // must be that one call, so a second spelling of any kind, such as a
    // download-URL builder, fails here instead of passing under the file's
    // name.
    const guest = files.find(({ path }) => path === 'src/api/guest.ts')!.source
    const occurrences = guest.match(/\/attachments\b/g) ?? []
    const uploadCalls = guest.match(/guestApi\.post\(\s*['"]\/attachments['"]\s*,/g) ?? []
    expect(occurrences.length, 'guest.ts mentions /attachments more than once').toBe(1)
    expect(uploadCalls.length, 'guest.ts must post to /attachments exactly once').toBe(1)
  })

  // And the one place that uses it has to ask the browser to save. The
  // server says so too; this is here so losing one does not lose both.
  it('uses the attachment URL only on a link that downloads', () => {
    const callers = files.filter(
      ({ path, source }) =>
        path !== 'src/api/tickets.ts' && source.includes('attachmentDownloadUrl'),
    )
    expect(callers.length, 'nothing links to an attachment any more').toBeGreaterThan(0)

    for (const { path, source } of callers) {
      // Every call site by character position, not by line. Searching from
      // the start of the line found the last "<" before the line's leading
      // whitespace, which is a different element: it rejected a correct
      // single-line <a download> and accepted a multi-line <a target="_blank">
      // whose className happened to contain the word "download".
      for (const call of callSites(source)) {
        const open = source.lastIndexOf('<', call)
        const element = source.slice(open, source.indexOf('>', open) + 1)
        const line = lineAt(source, call)
        expect(
          /^<\s*a\b/.test(element) && hasDownloadAttribute(element),
          `${path}:${line} uses an attachment URL outside an <a download>:\n${element}`,
        ).toBe(true)
      }
    }
  })

  // A blob or object URL is the other way to hand a browser something to
  // render, and it carries none of the server's headers — so it would defeat
  // the Go-side test completely. Checked across the whole frontend: there is
  // no legitimate use here today, so any appearance is worth a look.
  it('never turns a response into a blob or object URL', () => {
    const offenders = files
      .filter(({ source }) => /createObjectURL|new Blob\(/.test(source))
      .map(({ path }) => path)
    expect(
      offenders,
      'builds a blob, which renders outside the headers the server sends',
    ).toEqual([])
  })
})
