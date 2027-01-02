---
title: Security
type: moc
area: security
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Security

The threat model, every way in, and the defences that cut across features. Feature-specific defences live in the feature chapters; these notes tie them together.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

- [[threat-model]]: Assets, actors, trust boundaries, STRIDE-lite table.
- [[authn-overview]]: Every way into the system, mapped to its chapter.
- [[accepted-risks]]: Register: one row per accepted risk, each linked to its ADR.
- [[request-policy]]: The origin guard (the CSRF defence), one JSON decoder and its refusals, one error envelope.
- [[fresh-proof-reauth]]: Fresh proof, step-up, the reauth middleware and dialog.
- [[credential-lifecycle]]: Credentials die with their owner's authority.
- [[headers-and-csp]]: Security headers, CSP, and the CSP end-to-end proof.
- [[xss-and-content]]: Markdown sanitising, download-only attachments, untrusted MCP text.
- [[ssrf-and-outbound]]: safehttp, webhook targets, reputation and IdP fetches.
- [[idp-outbound-fetch]]: The one client for SAML metadata, OIDC discovery, the key set and the token response: 15 seconds, 4 MiB and 1 MiB caps, no https-to-http redirect, https at save with no loopback exception, a save that does not load is refused, the hourly retry and the OIDC backoff, the SAMLart refusal and what stays unbounded.
- [[secrets-and-crypto]]: JWT_SECRET, SESSION_SECRET, instance secrets, bcrypt cost and rehash, token hashing.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "Other protections"
- DESIGN.md, section "API hardening (1.3.0): request policy and credential lifecycle"
- DESIGN.md, section "MCP hardening (1.3.0)"
- DESIGN.md, section "Ticket text formatting"
- DESIGN.md, section "One request policy" (a child of "API hardening (1.3.0): request policy and credential lifecycle")
- DESIGN.md, section "Fresh proof for actions that make credentials (C-02)" (a child of "API hardening (1.3.0): request policy and credential lifecycle")
- DESIGN.md, section "A credential's life follows its owner's (C-03, F5)" (a child of "API hardening (1.3.0): request policy and credential lifecycle")
