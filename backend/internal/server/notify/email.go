// Package notify implements the notification.Dispatcher interface for email
// and webhook delivery.
package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/emailtemplate"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

// EmailDispatcher sends email notifications on ticket events.
// It sends nothing while the effective configuration says mail is not on.
type EmailDispatcher struct {
	cfg *config.Config
	// src is the effective outgoing-mail configuration, read on every send.
	src EmailConfig
	// templates holds the compiled defaults, by file name. An admin's edited
	// version, when there is one, is read at send time instead (#158).
	templates *template.Template
	overrides emailtemplate.Reader
	site      SiteNamer
}

// SiteNamer supplies the help desk's name for the shared header and footer.
// It is the one value in those that is not fixed text.
type SiteNamer interface {
	SiteName(ctx context.Context) string
}

// WithTemplates lets the admin's edited templates, header and footer take
// effect. Without it every mail is the compiled default.
func (d *EmailDispatcher) WithTemplates(r emailtemplate.Reader, site SiteNamer) *EmailDispatcher {
	d.overrides, d.site = r, site
	return d
}

// EmailConfig reads the effective outgoing-mail configuration (#872). The
// dispatcher calls it on every send: nothing is cached, so a change made on any
// replica is the one the next send uses. A read that fails is returned to the
// worker, which retries it; it is never taken for "off".
type EmailConfig func(ctx context.Context) (admin.EffectiveEmail, error)

// ErrEmailNotConfigured is returned by SendTest when SMTP is not set up.
var ErrEmailNotConfigured = errors.New("email is not configured")

// ErrSMTPPasswordUnreadable is returned when the stored SMTP password does not
// open: it was sealed under another SESSION_SECRET. Mail is not sent without
// it, and it is not sent anonymously either.
var ErrSMTPPasswordUnreadable = errors.New("the stored SMTP password cannot be read: it was sealed under another " +
	"SESSION_SECRET; enter it again under Admin, System, Email")

var errNoEmailConfig = errors.New("no outgoing email configuration is wired")

// NewEmailDispatcher parses the templates, whatever the state of the
// configuration, so mail that is switched on later can be sent. The
// configuration is read from src on every send.
func NewEmailDispatcher(cfg *config.Config, src EmailConfig) (*EmailDispatcher, error) {
	tmpl, err := template.ParseFS(templateFS, "templates/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("parsing email templates: %w", err)
	}
	return &EmailDispatcher{cfg: cfg, src: src, templates: tmpl}, nil
}

// SettingsReadError is a failed read of the outgoing-mail settings. Its text is
// the cause's, which is the store's own message and may name the database, so
// it is for the log. A handler that answers a browser does not show it: the
// template test send answers with a fixed 500 for this type.
type SettingsReadError struct{ err error }

func (e SettingsReadError) Error() string { return e.err.Error() }
func (e SettingsReadError) Unwrap() error { return e.err }

// readEffective reads the effective configuration through src. A failed read is
// a SettingsReadError, which the worker retries.
func readEffective(ctx context.Context, src EmailConfig) (admin.EffectiveEmail, error) {
	if src == nil {
		return admin.EffectiveEmail{}, errNoEmailConfig
	}
	eff, err := src(ctx)
	if err != nil {
		return admin.EffectiveEmail{}, SettingsReadError{err: err}
	}
	return eff, nil
}

// sendConfig is the configuration one send of mail uses. ok is false, with no
// error, when mail is not to be sent: the switch is off, or nothing is set up.
// The caller settles the row; nothing is retried. The off gate has read the same
// state just before this send; the two reads are milliseconds apart and both are
// kept, so that each send reads what it sends with.
func (d *EmailDispatcher) sendConfig(ctx context.Context) (c admin.SMTPConfig, ok bool, err error) {
	eff, err := readEffective(ctx, d.src)
	if err != nil || !eff.On() {
		return admin.SMTPConfig{}, false, err
	}
	if eff.PasswordUnreadable {
		return admin.SMTPConfig{}, false, ErrSMTPPasswordUnreadable
	}
	return eff.Config, true, nil
}

// sanitizeHeader strips CR and LF so user-controlled values interpolated into
// email headers cannot inject additional headers.
func sanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// ErrPermanent marks a delivery error that retrying cannot fix, such as an
// email template that does not render. The outbox worker fails the row at once
// on it instead of retrying (#456).
var ErrPermanent = errors.New("permanent delivery error")

// Dispatch sends an email for supported event types. Unsupported events are
// silently ignored. A template that fails to render, or a failed send, is
// returned: the outbox worker retries the second and fails the first at once
// (ErrPermanent), and either shows up in the admin email-health warning.
func (d *EmailDispatcher) Dispatch(ctx context.Context, event notification.Event) error {
	c, ok, err := d.sendConfig(ctx)
	if err != nil || !ok {
		return err
	}

	templateName, subject, to, data, ok := d.eventToEmail(event)
	if !ok || to == "" {
		return nil
	}

	view, _ := data.(map[string]string)
	subject, body, htmlBody, err := d.compose(ctx, strings.TrimSuffix(templateName, ".tmpl"), subject, view)
	if err != nil {
		return err
	}
	// A copy's mail is automated and says so (#696). Nothing else is.
	var headers []string
	if event.CCReadOnly {
		body, htmlBody = endWith(body, htmlBody, ccReadOnlyNotice)
	}
	if isCopyMail(event) {
		headers = append(headers, "Auto-Submitted: auto-generated")
		// Every copy's mail ends with the notice, read-only or not (S5).
		notice := ccNotice(d.siteName(ctx), event.TrackingNumber, d.cfg.BaseURL, event.CCAddedByRequester, event.CCReadOnly)
		body, htmlBody = endWith(body, htmlBody, notice)
	}
	return d.sendMessageWith(ctx, c, to, subject, body, htmlBody, headers)
}

// endWith ends a copy's mail with line: a line of the text part, and a
// paragraph before the close of the HTML part when it has one.
func endWith(body, htmlBody []byte, line string) ([]byte, []byte) {
	body = append(append(body, '\n'), []byte(line+"\n")...)
	if len(htmlBody) == 0 {
		return body, htmlBody
	}
	para := []byte(ccNoticeParagraph(line))
	if i := bytes.LastIndex(htmlBody, []byte("</body>")); i >= 0 {
		return body, append(append(append([]byte(nil), htmlBody[:i]...), para...), htmlBody[i:]...)
	}
	return body, append(append([]byte(nil), htmlBody...), para...)
}

// compose builds the subject, the plain-text part and, when the template has
// one, the HTML part of one mail: the template's edited version if the admin
// saved one, else the compiled default, wrapped in the shared header and footer
// (empty unless the admin wrote them).
//
// The HTML part exists when the template has saved HTML, OR when the header or
// footer does: once either has HTML, every mail is multipart, and a template
// with no HTML of its own has its text turned into paragraphs (links made
// clickable) and wrapped in them (htmlFromText). With no HTML saved anywhere a
// mail is one text part, exactly as before. The text part is never generated
// from the HTML: it is the separately edited text template.
//
// An edited version that no longer validates FAILS the mail, permanently,
// naming the template; it does not fall back to the default. The admin chose
// that knowing a reset or guest link could be missed (#158), and in return the
// failure is never quiet: it reaches the email-health warning, the startup log
// and the broken-template notice, and reverting is one click.
func (d *EmailDispatcher) compose(ctx context.Context, name, defaultSubject string, view map[string]string) (subject string, text, htmlPart []byte, err error) {
	def, ok := LookupTemplate(name)
	if !ok {
		return "", nil, nil, fmt.Errorf("no email template %q: %w", name, ErrPermanent)
	}
	ovs, err := d.storedOverrides(ctx, name, NameHeader, NameFooter)
	if err != nil {
		return "", nil, nil, err
	}

	subject, content := defaultSubject, ""
	ov, edited := ovs[name]
	if edited {
		subject, content, err = RenderTemplate(def, ov.Subject, ov.Body, view)
		if err != nil {
			return "", nil, nil, &staleTemplateError{label: def.Label, err: err}
		}
	} else {
		var buf bytes.Buffer
		if err := d.templates.ExecuteTemplate(&buf, name+".tmpl", view); err != nil {
			// Used to be swallowed ("non-fatal"), which made the worker delete the
			// row as delivered: a broken template lost every mail silently.
			return "", nil, nil, fmt.Errorf("rendering %s.tmpl: %w: %w", name, ErrPermanent, err)
		}
		content = buf.String()
	}

	header, err := d.renderShell(ctx, ovs, NameHeader)
	if err != nil {
		return "", nil, nil, err
	}
	footer, err := d.renderShell(ctx, ovs, NameFooter)
	if err != nil {
		return "", nil, nil, err
	}
	text = []byte(header + content + footer)

	ownHTML, textSource := "", def.DefaultBody
	if edited {
		ownHTML, textSource = ov.HTML, ov.Body
	}
	if ownHTML != "" || ovs[NameHeader].HTML != "" || ovs[NameFooter].HTML != "" {
		htmlPart, err = d.composeHTML(ctx, def, ownHTML, textSource, view, ovs)
		if err != nil {
			return "", nil, nil, err
		}
	}
	return subject, text, htmlPart, nil
}

// composeHTML renders the HTML part: the template's HTML between the saved
// header's and footer's. The length limit is on the whole, which is what a mail
// client clips.
func (d *EmailDispatcher) composeHTML(ctx context.Context, def TemplateDef, src, text string, view map[string]string, ovs map[string]emailtemplate.Override) ([]byte, error) {
	var content string
	var err error
	if src != "" {
		content, err = RenderHTML(def, src, view)
		if err != nil {
			return nil, &staleTemplateError{label: def.Label, err: err}
		}
	} else {
		// No HTML of its own: the text, as paragraphs. The text was rendered
		// from the same source a moment ago, so it is valid.
		content, err = d.contentFromText(def, text, view)
		if err != nil {
			return nil, err
		}
	}
	header, err := d.renderShellHTML(ctx, ovs, NameHeader)
	if err != nil {
		return nil, err
	}
	footer, err := d.renderShellHTML(ctx, ovs, NameFooter)
	if err != nil {
		return nil, err
	}
	return joinHTML(def, header, content, footer)
}

// contentFromText is a template's text as the HTML part's body.
func (d *EmailDispatcher) contentFromText(def TemplateDef, text string, view map[string]string) (string, error) {
	src, err := htmlFromText(def, text)
	if err != nil {
		return "", fmt.Errorf("email template %q: turning the text into HTML: %w: %w", def.Label, ErrPermanent, err)
	}
	out, err := RenderHTMLUnchecked(def, src, view)
	if err != nil {
		return "", fmt.Errorf("email template %q: rendering the text as HTML: %w: %w", def.Label, ErrPermanent, err)
	}
	return out, nil
}

// joinHTML puts the three pieces together and holds the whole to the cap.
func joinHTML(def TemplateDef, header, content, footer string) ([]byte, error) {
	if n := len(header) + len(content) + len(footer); n > MaxRenderedHTMLBytes {
		return nil, fmt.Errorf("email template %q: the HTML part comes to %d bytes with the header and footer, and mail clients cut off what is over 100 KiB; shorten it: %w",
			def.Label, n, ErrPermanent)
	}
	joined := header + content + footer
	// The bytes that will be sent get the same markup check as the source did.
	if te := checkRenderedHTML(joined); te != nil {
		return nil, fmt.Errorf("email template %q: the HTML that would be sent is refused (%s): %w", def.Label, te.Message, ErrPermanent)
	}
	return []byte(joined), nil
}

// storedOverrides reads the rows for these names in one lookup. A failed read
// is returned as it is, so the worker retries: the database having a bad
// moment is not the template's fault, and sending the default instead would
// quietly drop the admin's wording.
func (d *EmailDispatcher) storedOverrides(ctx context.Context, names ...string) (map[string]emailtemplate.Override, error) {
	if d.overrides == nil {
		return nil, nil
	}
	ovs, err := d.overrides.Overrides(ctx, names...)
	if err != nil {
		return nil, fmt.Errorf("reading edited email templates: %w", err)
	}
	return ovs, nil
}

func (d *EmailDispatcher) siteName(ctx context.Context) string {
	if d.site == nil {
		return "Go Help Desk"
	}
	return d.site.SiteName(ctx)
}

// renderShell renders the saved header or footer, or "" when there is none.
func (d *EmailDispatcher) renderShell(ctx context.Context, ovs map[string]emailtemplate.Override, name string) (string, error) {
	ov, ok := ovs[name]
	if !ok {
		return "", nil
	}
	def, _ := LookupTemplate(name)
	_, text, err := RenderTemplate(def, ov.Subject, ov.Body, map[string]string{"SiteName": d.siteName(ctx)})
	if err != nil {
		return "", &staleTemplateError{label: def.Label, err: err}
	}
	return text, nil
}

// renderShellHTML renders the saved header's or footer's HTML part: its HTML, or
// when it has only text, that text as paragraphs (so a text-only footer is not
// lost from an HTML part that exists because the header has HTML). "" when it
// has neither. Whether an HTML part exists at all is decided by the caller.
func (d *EmailDispatcher) renderShellHTML(ctx context.Context, ovs map[string]emailtemplate.Override, name string) (string, error) {
	ov, ok := ovs[name]
	if !ok {
		return "", nil
	}
	def, _ := LookupTemplate(name)
	vars := map[string]string{"SiteName": d.siteName(ctx)}
	switch {
	case ov.HTML != "":
		out, err := RenderHTML(def, ov.HTML, vars)
		if err != nil {
			return "", &staleTemplateError{label: def.Label, err: err}
		}
		return out, nil
	case ov.Body != "":
		return d.shellTextAsHTML(def, ov.Body, vars)
	}
	return "", nil
}

func (d *EmailDispatcher) shellTextAsHTML(def TemplateDef, text string, vars map[string]string) (string, error) {
	src, err := htmlFromText(def, text)
	if err == nil {
		var out string
		if out, err = RenderHTMLUnchecked(def, src, vars); err == nil {
			return out, nil
		}
	}
	return "", &staleTemplateError{label: def.Label, err: err}
}

// staleTemplateError is an edited template that does not validate any more.
// Its text is what the outbox keeps as the failure reason and the admin reads,
// so it names the template and the problem and holds no address.
type staleTemplateError struct {
	label string
	err   error
}

func (e *staleTemplateError) Error() string {
	return fmt.Sprintf("email template %q: your edited version does not work with this release (%s); revert it under Admin, Email templates",
		e.label, e.err)
}

func (e *staleTemplateError) Unwrap() error { return e.err }

// Is makes it permanent: the text cannot change by itself, so the worker fails
// the row at once instead of retrying.
func (e *staleTemplateError) Is(target error) bool { return target == ErrPermanent }

// Preview is a draft rendered with sample data, as it would be mailed. HTML is
// empty when the draft has no HTML part.
type Preview struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
	HTML    string `json:"html"`
}

// PreviewDraft is PreviewDraftHTML for a draft with no HTML part.
func (d *EmailDispatcher) PreviewDraft(ctx context.Context, def TemplateDef, subject, body, trackingPrefix string) (Preview, error) {
	return d.PreviewDraftHTML(ctx, def, subject, body, "", trackingPrefix)
}

// PreviewDraftHTML renders an unsaved draft of def with sample data, inside the
// saved header and footer. Drafting the header or footer itself shows it
// around a sample ticket mail. Nothing is sent or stored. An invalid draft is
// an *InvalidTemplateError holding every problem, text and HTML together, so
// the editor can mark each field; a draft whose HTML part would come to more
// than the size limit once joined with the header and footer is one too.
func (d *EmailDispatcher) PreviewDraftHTML(ctx context.Context, def TemplateDef, subject, body, htmlSrc, trackingPrefix string) (Preview, error) {
	errs := append(ValidateTemplate(def, subject, body), ValidateHTML(def, htmlSrc)...)
	if len(errs) > 0 {
		return Preview{}, &InvalidTemplateError{Errors: errs}
	}
	names := make([]string, 0, len(contentDefs)+2)
	for _, t := range Templates() {
		names = append(names, t.Name)
	}
	ovs, err := d.storedOverrides(ctx, names...)
	if err != nil {
		return Preview{}, err
	}
	if te := CheckJoinedHTML(def, ovs, emailtemplate.Override{Name: def.Name, Subject: subject, Body: body, HTML: htmlSrc}, d.siteName(ctx)); te != nil {
		return Preview{}, &InvalidTemplateError{Errors: []TemplateError{*te}}
	}

	vars := SampleVars(def, d.cfg.BaseURL, trackingPrefix)
	if _, has := vars["SiteName"]; has {
		vars["SiteName"] = d.siteName(ctx) // the real name, not the sample's
	}
	renderedSubject, renderedBody, err := RenderTemplate(def, subject, body, vars)
	if err != nil {
		return Preview{}, err
	}
	renderedHTML, err := RenderHTML(def, htmlSrc, vars)
	if err != nil {
		return Preview{}, err
	}
	header, err := d.renderShell(ctx, ovs, NameHeader)
	if err != nil {
		return Preview{}, err
	}
	footer, err := d.renderShell(ctx, ovs, NameFooter)
	if err != nil {
		return Preview{}, err
	}
	headerHTML, err := d.renderShellHTML(ctx, ovs, NameHeader)
	if err != nil {
		return Preview{}, err
	}
	footerHTML, err := d.renderShellHTML(ctx, ovs, NameFooter)
	if err != nil {
		return Preview{}, err
	}
	// Which parts have HTML of their own decides whether there is an HTML part;
	// a text-only shell is carried into one, it does not make one.
	headerOwn, footerOwn := ovs[NameHeader].HTML != "", ovs[NameFooter].HTML != ""
	// The draft of a shell replaces what is saved for it, text or HTML.
	if def.Shell {
		shellHTML := renderedHTML
		if shellHTML == "" && body != "" {
			if shellHTML, err = d.shellTextAsHTML(def, body, vars); err != nil {
				return Preview{}, err
			}
		}
		if def.Name == NameHeader {
			headerOwn, headerHTML = htmlSrc != "", shellHTML
		} else {
			footerOwn, footerHTML = htmlSrc != "", shellHTML
		}
		if body == "" && htmlSrc == "" {
			if def.Name == NameHeader {
				headerHTML = ""
			} else {
				footerHTML = ""
			}
		}
	}
	switch def.Name {
	case NameHeader:
		header = renderedBody
	case NameFooter:
		footer = renderedBody
	}

	contentDef, contentHTML, contentText := def, renderedHTML, body
	if def.Shell {
		// Around a sample mail, so the admin sees it in place.
		sample, _ := LookupTemplate("ticket_created")
		sampleVars := SampleVars(sample, d.cfg.BaseURL, trackingPrefix)
		renderedSubject, renderedBody, err = RenderTemplate(sample, sample.DefaultSubject, sample.DefaultBody, sampleVars)
		if err != nil {
			return Preview{}, err
		}
		contentDef, contentHTML, contentText, vars = sample, "", sample.DefaultBody, sampleVars
	}
	p := Preview{Subject: renderedSubject, Body: header + renderedBody + footer}
	if contentHTML != "" || headerOwn || footerOwn {
		if contentHTML == "" {
			if contentHTML, err = d.contentFromText(contentDef, contentText, vars); err != nil {
				return Preview{}, err
			}
		}
		joined, err := joinHTML(def, headerHTML, contentHTML, footerHTML)
		if err != nil {
			return Preview{}, err
		}
		p.HTML = string(joined)
	}
	return p, nil
}

// SendTest mails a preview to one address with "[Test] " in front of the
// subject, so it cannot be mistaken for a real notification. The caller picks
// the address; the request that triggers this carries none.
func (d *EmailDispatcher) SendTest(ctx context.Context, to string, p Preview) error {
	eff, err := readEffective(ctx, d.src)
	if err != nil {
		return err
	}
	// The switch does not matter here: a test is the administrator mailing
	// themselves on purpose, so only a complete configuration is needed.
	if !eff.Configured() {
		return ErrEmailNotConfigured
	}
	if eff.PasswordUnreadable {
		return ErrSMTPPasswordUnreadable
	}
	var htmlBody []byte
	if p.HTML != "" {
		htmlBody = []byte(p.HTML)
	}
	return d.sendMessage(ctx, eff.Config, to, "[Test] "+p.Subject, []byte(p.Body), htmlBody)
}

// smtpTestTimeout bounds one test send. The dial and the exchange share this one
// budget, so the send answers well inside the handler's write timeout.
const smtpTestTimeout = 10 * time.Second

// SMTPTestResult is the outcome of one test send (#872). OK means the server
// accepted the message; otherwise Stage is the step that failed. Code is the
// server's reply code, or 0 when the step gave none. Message is one of the fixed
// sentences of the delivery, or empty. No banner, reply text or credential is
// ever in it.
type SMTPTestResult struct {
	OK            bool   `json:"ok"`
	Stage         string `json:"stage"`
	TLS           string `json:"tls"`
	Authenticated bool   `json:"authenticated"`
	Code          int    `json:"code"`
	Message       string `json:"message"`
}

// SendSMTPTest sends one fixed message to to, through c: the configuration the
// caller chose, whichever source it came from. The switch is not read, and the
// whole delivery runs as it does for real mail (the dial guard, the certificate
// checks, the credential rules).
func (d *EmailDispatcher) SendSMTPTest(ctx context.Context, c admin.SMTPConfig, to string) SMTPTestResult {
	site, base := "the help desk", ""
	if d.site != nil {
		if n := d.site.SiteName(ctx); n != "" {
			site = n
		}
	}
	if d.cfg != nil {
		base = d.cfg.BaseURL
	}
	subject := "[Test] Outgoing email from " + site
	body := fmt.Sprintf("This is a test from %s (%s). If you can read it, outgoing email works.", site, base)
	o := smtpOptionsFor(c)
	o.Timeout = smtpTestTimeout
	return smtpTestSend(ctx, o, c.From, to, subject, body)
}

// smtpTestSend is SendSMTPTest over the given options, so a test can aim it at
// a fake server.
func smtpTestSend(ctx context.Context, o smtpOptions, from, to, subject, body string) SMTPTestResult {
	tr := &smtpTrace{stage: "connect", tls: "none"}
	o.trace = tr
	// A sender or recipient the message builder refuses is a fault of the
	// configuration, found before anything is said to the server: its parser
	// text is never the result.
	if _, _, err := validateSendAddresses(to, from); err != nil {
		return SMTPTestResult{Stage: "mail_from", TLS: "none", Message: "The sender or recipient address is not valid for this server."}
	}
	err := deliver(ctx, o, from, to, subject, []byte(body), nil, nil)
	res := SMTPTestResult{Stage: tr.stage, TLS: tr.tls, Authenticated: tr.authenticated}
	if err == nil {
		res.OK, res.Stage = true, "done"
		return res
	}
	res.Message = err.Error()
	var rep *smtpReplyError
	if errors.As(err, &rep) {
		res.Code, res.Message = rep.code, rep.Error()
	}
	return res
}

// eventToEmail decides what to send. It deliberately sends no content.
//
// Ticket emails used to carry the ticket subject and the reply body. That makes
// the message a carrier for text somebody else chose, sent from a domain the
// recipient trusts — content spoofing, CWE-640. It was not theoretical here:
// filing a ticket with a chosen subject was enough to have this server mail
// that text out over its own reputation.
//
// So the email now says only that something happened, names the ticket by its
// tracking number, and links to it. The tracking number and the address both
// come off the persisted ticket (Event.TrackingNumber, Event.Recipient), never
// out of Event.Payload, which carries request text. The content stays in the
// application behind the login that already guards it.
func (d *EmailDispatcher) eventToEmail(event notification.Event) (templateName, subject, to string, data any, ok bool) {
	if event.Recipient == "" {
		return "", "", "", nil, false
	}

	// Every part of the link is trusted: a token this server minted, or the
	// ticket's own identifier, on the configured base URL.
	//
	// A guest has no account, so the token is how they reach their own ticket.
	// This does not reopen what 1.2.0 closed — that removed CONTENT chosen by
	// whoever filed the ticket, its subject line and reply bodies, from mail
	// sent over the operator's domain. A link this server generated is not
	// that, and the message still carries nothing anyone else wrote.
	// A guest link carries the token in the URL FRAGMENT, not the path.
	//
	// A fragment is never sent to a server. Not to this one, not to a proxy in
	// front of it, not in a Referer header. The path form was logged verbatim
	// at INFO by requestLogger on the browser's first request for the SPA
	// shell — the application's own access log was the leak the frontend
	// comment claimed to be defending against — and no amount of redaction
	// makes it safe in every proxy, CDN and aggregator in front of us.
	//
	// The SPA reads location.hash and clears it. The server never learns it
	// except as an Authorization header on the API calls that need it.
	path := "/tickets/" + event.TicketID.String()
	// Staff sign in; a guest credential has no place in their mail, whatever
	// the event carries.
	if event.GuestToken != "" && !isStaffMail(event.Type) {
		path = "/g#" + event.GuestToken
	}
	// A guest requester is sent the page that asks for a fresh link (#696, the
	// owner's ruling): minting one here would rotate the link they hold.
	if event.CCNotifyRequester && event.CCRequesterGuest {
		path = "/track"
	}
	view := map[string]string{
		"TrackingNumber": event.TrackingNumber,
		"TicketURL":      strings.TrimRight(d.cfg.BaseURL, "/") + path,
	}
	// An SLA alert names its targets through one more variable, built here from
	// the typed field the sweep set, never from Payload (#670). An event with no
	// usable alert has nothing true to say, so it sends nothing.
	if isSLAMail(event.Type) {
		status, ok := slaStatus(event.SLA)
		if !ok {
			return "", "", "", nil, false
		}
		view["SLAStatus"] = status
	}

	templateName, ok = emailTemplateFor(event)
	if !ok {
		return "", "", "", nil, false
	}
	// The default subject is the registry's text, so the one the editor shows
	// as "the default" is the one a never-edited instance sends. A missing
	// tracking number costs the subject its reference, not the customer the
	// notification.
	def, found := LookupTemplate(strings.TrimSuffix(templateName, ".tmpl"))
	if !found {
		return "", "", "", nil, false
	}
	subject, err := execute(def, def.DefaultSubject, view)
	if err != nil {
		return "", "", "", nil, false
	}
	return templateName, subject, event.Recipient, view, true
}

// emailTemplateFor picks the template for an event.
//
// ticket_status_changed, ticket_resolved and ticket_reopened send only to a
// guest — Recipient is empty for a ticket with a reporter account, so
// eventToEmail returns before here. An account holder signs in and sees a
// status change; mailing them every transition would be a stream of email
// nobody asked for, carrying a link they do not need. They exist because
// rotation has to deliver its replacement: each invalidates the link already
// in the guest's inbox, so each has to carry the new one or the guest is
// locked out.
//
// Staff mail (#441) follows the same no-content rule: the tracking number and
// a link to the ticket behind the sign-in, nothing a requester wrote.
// Somebody mailed because of their group is told it is their group's ticket,
// and a follower that it is one they follow: "assigned to you" would be false
// for them.
func emailTemplateFor(event notification.Event) (string, bool) {
	staff := func(base string) (string, bool) {
		switch event.StaffReason {
		case notification.SwitchGroup:
			return base + "_group.tmpl", true
		case notification.SwitchFollow:
			return base + "_follow.tmpl", true
		}
		return base + ".tmpl", true
	}
	switch event.Type {
	case notification.EventTicketCreated:
		// A follow-up of a closed ticket is told in its own words (#625).
		if event.FollowUp {
			return "ticket_follow_up_created.tmpl", true
		}
		return "ticket_created.tmpl", true
	case notification.EventTicketReplied:
		return "ticket_replied.tmpl", true
	case notification.EventTicketStatusChanged:
		return "ticket_status_changed.tmpl", true
	case notification.EventTicketResolved:
		return "ticket_resolved.tmpl", true
	case notification.EventTicketReopened:
		return "ticket_reopened.tmpl", true
	case notification.EventStaffAssigned:
		return staff("staff_assigned")
	case notification.EventStaffRequesterReplied:
		return staff("staff_requester_replied")
	case notification.EventStaffReopened:
		return staff("staff_reopened")
	case notification.EventStaffSLABreached:
		return staff("staff_sla_breached")
	case notification.EventStaffSLAAtRisk:
		return staff("staff_sla_at_risk")
	case notification.EventTicketRequesterChanged:
		return "ticket_requester_changed.tmpl", true
	case notification.EventGuestLinkResent:
		return "guest_link.tmpl", true
	case notification.EventTicketCCAdded:
		// The requester is told a copy was added for them; the copy is told
		// it was copied (#696).
		if event.CCNotifyRequester && event.CCRequesterGuest {
			return "ticket_cc_added_notice_guest.tmpl", true
		}
		if event.CCNotifyRequester {
			return "ticket_cc_added_notice.tmpl", true
		}
		return "ticket_cc_added.tmpl", true
	}
	return "", false
}

// isStaffMail reports whether t is one of the staff.* mails, which sign in
// through a link to the ticket and never carry a guest credential.
func isStaffMail(t notification.EventType) bool {
	switch t {
	case notification.EventStaffAssigned, notification.EventStaffRequesterReplied, notification.EventStaffReopened:
		return true
	}
	return isSLAMail(t)
}

// isSLAMail reports whether t is one of the two staff SLA mails (#670).
func isSLAMail(t notification.EventType) bool {
	return t == notification.EventStaffSLABreached || t == notification.EventStaffSLAAtRisk
}

// slaStatus is the sentence an SLA mail names its targets with: exactly one of
// eight, chosen by which targets breached and which are at risk, and built here
// from the two enum lists so that no text anyone typed can reach it (#670). ok is
// false for anything the sweep cannot raise: no alert, no target, a target in
// both lists or one that is not a target. Order within a list does not matter.
func slaStatus(a *notification.SLAAlert) (string, bool) {
	if a == nil {
		return "", false
	}
	breached, ok1 := targetMask(a.Breached)
	atRisk, ok2 := targetMask(a.AtRisk)
	if !ok1 || !ok2 {
		return "", false
	}
	const both = maskResponse | maskResolution
	switch [2]uint8{breached, atRisk} {
	case [2]uint8{maskResponse, 0}:
		return "Response breached", true
	case [2]uint8{maskResolution, 0}:
		return "Resolution breached", true
	case [2]uint8{both, 0}:
		return "Response and resolution breached", true
	case [2]uint8{maskResponse, maskResolution}:
		return "Response breached; resolution at risk", true
	case [2]uint8{maskResolution, maskResponse}:
		return "Resolution breached; response at risk", true
	case [2]uint8{0, maskResponse}:
		return "Response at risk", true
	case [2]uint8{0, maskResolution}:
		return "Resolution at risk", true
	case [2]uint8{0, both}:
		return "Response and resolution at risk", true
	}
	return "", false
}

const (
	maskResponse   uint8 = 1
	maskResolution uint8 = 2
)

// targetMask is the set of targets in a list; ok is false for a name that is
// not a target.
func targetMask(ts []notification.SLATarget) (m uint8, ok bool) {
	for _, t := range ts {
		switch t {
		case notification.SLATargetResponse:
			m |= maskResponse
		case notification.SLATargetResolution:
			m |= maskResolution
		default:
			return 0, false
		}
	}
	return m, true
}

// SendVerificationEmail sends a transactional email containing the account
// verification link. It implements registration.Mailer.
func (d *EmailDispatcher) SendVerificationEmail(ctx context.Context, to, token, baseURL string) error {
	c, ok, err := d.sendConfig(ctx)
	if err != nil || !ok {
		return err
	}
	return d.sendAccountMail(ctx, c, to, "email_verification", map[string]string{
		"VerifyURL": baseURL + "/verify-email#token=" + token,
	})
}

// SendPasswordResetEmail sends the link a "forgot password" request is
// answered with (#451). It implements passwordreset.Mailer. The link's host
// comes from baseURL, which the caller takes from configuration, never from a
// request.
func (d *EmailDispatcher) SendPasswordResetEmail(ctx context.Context, to, token, baseURL string) error {
	c, ok, err := d.sendConfig(ctx)
	if err != nil || !ok {
		return err
	}
	return d.sendAccountMail(ctx, c, to, "password_reset", map[string]string{
		"ResetURL": baseURL + "/reset-password#token=" + token,
	})
}

func (d *EmailDispatcher) sendAccountMail(ctx context.Context, c admin.SMTPConfig, to, name string, view map[string]string) error {
	def, _ := LookupTemplate(name)
	defaultSubject, err := execute(def, def.DefaultSubject, view)
	if err != nil {
		return fmt.Errorf("rendering %s subject: %w: %w", name, ErrPermanent, err)
	}
	subject, body, htmlBody, err := d.compose(ctx, name, defaultSubject, view)
	if err != nil {
		return err
	}
	return d.sendMessage(ctx, c, to, subject, body, htmlBody)
}

// send builds a MIME message with sanitized headers and quoted-printable-encoded
// body, then hands it to smtp.SendMail. All user-controlled input passes through
// validation (mail.ParseAddress) or encoding (quoted-printable / sanitizeHeader)
// before reaching the SMTP sink.
// validateSendAddresses parses and validates the recipient and sender
// addresses, rejecting header-injection attempts (a CRLF/LF-bearing address
// would otherwise let an attacker smuggle extra SMTP headers, e.g. a forged
// Bcc, into the message). Pulled out of send() so this pure validation logic
// is testable without an actual SMTP server to send through.
func validateSendAddresses(to, from string) (toAddr, fromAddr *mail.Address, err error) {
	toAddr, err = mail.ParseAddress(to)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid recipient address: %w", err)
	}
	fromAddr, err = mail.ParseAddress(from)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid sender address: %w", err)
	}
	return toAddr, fromAddr, nil
}

func (d *EmailDispatcher) send(ctx context.Context, c admin.SMTPConfig, to, subject string, body []byte) error {
	return d.sendMessage(ctx, c, to, subject, body, nil)
}

// sendMessage is send with an optional HTML part. With none the message is one
// text/plain part, byte for byte what it was before the HTML part existed; with
// one it is multipart/alternative, text first (the last part is the one a
// client prefers).
func (d *EmailDispatcher) sendMessage(ctx context.Context, c admin.SMTPConfig, to, subject string, body, htmlBody []byte) error {
	return d.sendMessageWith(ctx, c, to, subject, body, htmlBody, nil)
}

// sendMessageWith is sendMessage with extra header lines, each "Name: value",
// written after Subject. The lines are the server's own, never request text.
func (d *EmailDispatcher) sendMessageWith(ctx context.Context, c admin.SMTPConfig, to, subject string, body, htmlBody []byte, headers []string) error {
	opts := smtpOptionsFor(c)
	opts.Timeout = smtpTimeout
	return deliver(ctx, opts, c.From, to, subject, body, htmlBody, headers)
}

// deliver builds the message and hands it to the server the options name. The
// test send (#872) and every real send go through it, so they share one message
// and one delivery.
func deliver(ctx context.Context, opts smtpOptions, from, to, subject string, body, htmlBody []byte, headers []string) error {
	toAddr, fromAddr, err := validateSendAddresses(to, from)
	if err != nil {
		return err
	}

	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\n", fromAddr.String())
	// toAddr.Address, not toAddr.String(): ParseAddress accepts a display name
	// and String() puts it back, so `"text" <victim@example.com>` would deliver
	// whatever text the sender chose in a header of a message sent from this
	// server's domain. The bare address is all a recipient needs.
	fmt.Fprintf(&msg, "To: <%s>\r\n", toAddr.Address)
	fmt.Fprintf(&msg, "Subject: %s\r\n", encodeSubject(subject))
	fmt.Fprintf(&msg, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	id, err := randomHex()
	if err != nil {
		return err
	}
	fmt.Fprintf(&msg, "Message-ID: <%s@%s>\r\n", id, fromAddr.Address[strings.LastIndex(fromAddr.Address, "@")+1:])
	for _, h := range headers {
		fmt.Fprintf(&msg, "%s\r\n", sanitizeHeader(h))
	}
	msg.WriteString("MIME-Version: 1.0\r\n")

	if len(htmlBody) == 0 {
		msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		msg.WriteString("Content-Transfer-Encoding: quoted-printable\r\n")
		msg.WriteString("\r\n")
		if err := writeQP(&msg, body); err != nil {
			return err
		}
	} else {
		boundary, err := randomHex()
		if err != nil {
			return err
		}
		fmt.Fprintf(&msg, "Content-Type: multipart/alternative; boundary=%s\r\n\r\n", boundary)
		for _, part := range []struct {
			mediaType string
			body      []byte
		}{{"text/plain", body}, {"text/html", htmlBody}} {
			fmt.Fprintf(&msg, "--%s\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary, part.mediaType)
			if err := writeQP(&msg, part.body); err != nil {
				return err
			}
			// The line break before a delimiter belongs to the delimiter.
			msg.WriteString("\r\n")
		}
		fmt.Fprintf(&msg, "--%s--\r\n", boundary)
	}

	return sendMail(ctx, opts, fromAddr.Address, toAddr.Address, msg.Bytes())
}

func writeQP(w io.Writer, body []byte) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write(body); err != nil {
		return fmt.Errorf("encoding body: %w", err)
	}
	if err := qp.Close(); err != nil {
		return fmt.Errorf("closing encoder: %w", err)
	}
	return nil
}

// randomHex names a message (Message-ID) and its MIME boundary. A
// quoted-printable body cannot contain a line that starts with "--" and this
// many random characters, so no part can end the message early; being random is
// also what stops a guessable boundary being aimed at.
func randomHex() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("reading random bytes for a mail header: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// encodeSubject makes a subject safe for a header line: ASCII is sent as it is,
// anything else as RFC 2047 encoded words. mime puts all the words on one line,
// which a long subject takes past the 998 bytes a line may have, so they are
// folded. A "?" inside a word is encoded, so the separator is never subject text.
func encodeSubject(subject string) string {
	s := sanitizeHeader(subject)
	enc := mime.QEncoding.Encode("utf-8", s)
	if enc == s {
		return s
	}
	return strings.ReplaceAll(enc, "?= =?", "?=\r\n =?")
}

// smtpTimeout is the budget of one real delivery: the dial and the whole
// exchange share it, from one deadline (see sendMail).
//
// net/smtp.SendMail dials with no timeout and sets no deadline, so a relay that
// accepts the connection and then stops responding would hold the outbox
// worker, and every mail queued behind this one, for ever.
const smtpTimeout = 20 * time.Second

// smtpOptions is everything one delivery needs to know about the server.
type smtpOptions struct {
	Addr string // host:port
	// Mode is how the connection is secured. The empty mode is auto.
	Mode     admin.Security
	User     string
	Password admin.SMTPSecret
	// Implicit means TLS from the first byte, not STARTTLS.
	Implicit bool
	// Timeout is the budget of the whole delivery, dial and exchange together.
	Timeout time.Duration

	// Test hooks. Production leaves them nil: RootCAs nil means the system
	// roots, and verification is never switched off, only extended. dial
	// replaces the whole connect (and with it the pre-connect guard); lookup
	// stands in for the resolver, so a test can make a name resolve to several
	// addresses.
	RootCAs *x509.CertPool
	dial    func(ctx context.Context, network, addr string) (net.Conn, error)
	lookup  func(host string) ([]string, error)

	// trace records how far the delivery got, for the test send (#872). Nil for
	// a real send, which records nothing.
	trace *smtpTrace
}

// smtpTrace is the test send's account of one delivery: the step it is at, the
// TLS mode it reached, and whether the server signed the client in. It holds no
// text from the server.
type smtpTrace struct {
	stage         string
	tls           string
	authenticated bool
}

// at names the step the delivery is about to take, for the trace.
func (o smtpOptions) at(stage string) {
	if o.trace != nil {
		o.trace.stage = stage
	}
}

// usesImplicitTLS reports whether a port is the implicit-TLS submission port.
// Chosen by port in auto mode: 465 speaks TLS from the first byte, so a
// STARTTLS client waited on a banner that never came and hung until the timeout.
func usesImplicitTLS(port int) bool { return port == 465 }

// implicitTLS decides from the mode: tls is always implicit, starttls and none
// never are, and auto keeps today's rule, which is by port.
func implicitTLS(mode admin.Security, port int) bool {
	switch mode {
	case admin.SecurityTLS:
		return true
	case admin.SecurityStartTLS, admin.SecurityNone:
		return false
	}
	return usesImplicitTLS(port)
}

// smtpOptionsFor builds the delivery for one effective configuration. It is
// built per send, from the configuration that send read.
func smtpOptionsFor(c admin.SMTPConfig) smtpOptions {
	// An IPv6 host may be typed in brackets, as SMTP_HOST=[::1] always was. The
	// join adds its own brackets, so one pair is taken off first.
	host := strings.TrimSuffix(strings.TrimPrefix(c.Host, "["), "]")
	return smtpOptions{
		Addr:     net.JoinHostPort(host, strconv.Itoa(c.Port)),
		Mode:     c.Security,
		User:     c.User,
		Password: c.Password,
		Implicit: implicitTLS(c.Security, c.Port),
	}
}

// isPrivateIP reports loopback, RFC 1918 (10/8, 172.16/12, 192.168/16) and
// IPv6 unique local addresses (fc00::/7), and nothing else. Link-local and
// carrier-grade NAT ranges are deliberately not private here.
func isPrivateIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate()
}

// peerIP is the address the connection actually reached, not the one the
// configured name resolved to some time earlier: the rule is about where the
// bytes go.
func peerIP(conn net.Conn) net.IP {
	if a, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		return a.IP
	}
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

// refusedPeer is the dial guard. It looks at the address the connection
// reached, so a name that resolves to a refused address is refused too, and
// an address it cannot read is refused. Link-local (which holds the cloud
// metadata services), unspecified, multicast and the other ranges in
// admin.SMTPAddressRefused are never spoken to.
func refusedPeer(conn net.Conn) bool {
	a, ok := netip.AddrFromSlice(peerIP(conn))
	return !ok || admin.SMTPAddressRefused(a)
}

// The fixed sentences a delivery fails with. None carries a server's banner,
// its reply text, or a credential: an error reaches the log and the
// administrator's warning, and the reply text is the server's to choose.
var (
	errSMTPConnect     = errors.New("could not connect to the SMTP server")
	errSMTPNoName      = errors.New("The name does not resolve.")
	errSMTPAddress     = errors.New("the SMTP server address is not a host and a port")
	errSMTPRefused     = errors.New("the SMTP server address is not allowed: it is link-local, a cloud metadata address, unspecified or multicast")
	errSMTPStopped     = errors.New("the SMTP delivery did not finish: it timed out or was stopped")
	errSMTPGreeting    = errors.New("SMTP greeting failed")
	errSMTPNoSTARTTLS  = errors.New("SMTP server does not offer STARTTLS, which this configuration requires")
	errSMTPNoAUTH      = errors.New("SMTP server does not offer AUTH but a user name is set")
	errSMTPCertUntrust = errors.New("SMTP TLS: the server's certificate is not trusted")
	errSMTPCertName    = errors.New("SMTP TLS: the server's certificate is for another name")
	errSMTPCertExpired = errors.New("SMTP TLS: the server's certificate has expired")
	errSMTPTLS         = errors.New("SMTP TLS handshake failed")
	errSMTPWrite       = errors.New("could not write the message to the SMTP server")
)

// plainRefused is the refusal of an unencrypted connection, with its cause: the
// credentials it would carry, or the address it goes to. The mode is in the
// sentence because none never tries STARTTLS, so it must not say it was offered.
func plainRefused(mode admin.Security, creds bool) error {
	switch {
	case creds && mode == admin.SecurityNone:
		return errors.New("the SMTP connection is not encrypted, and a user name or password is set: refusing to send")
	case creds:
		return errors.New("SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send")
	case mode == admin.SecurityNone:
		return errors.New("the SMTP connection is not encrypted, and the address is not private: refusing to send")
	}
	return errors.New("SMTP server does not offer STARTTLS, and the connection is not encrypted, to an address that is not private: refusing to send")
}

// refuseControl is the dial guard's first line. net.Dialer calls it with each
// address it is about to connect to, after name resolution, and a refused
// address is never connected to: no SYN goes out, so the answer does not depend
// on whether the port is open. The dialer then tries the next address.
func refuseControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errSMTPRefused
	}
	a, err := netip.ParseAddr(host)
	if err != nil || admin.SMTPAddressRefused(a) {
		return errSMTPRefused
	}
	return nil
}

// dialSMTP connects to the server, within ctx: the delivery's one budget and its
// cancellation both bound the connect. The dialer's Control is the guard before
// the connect; the caller still checks the peer reached (the second line).
func dialSMTP(ctx context.Context, o smtpOptions, host, port string) (net.Conn, error) {
	addr := net.JoinHostPort(host, port)
	if o.dial != nil {
		return o.dial(ctx, "tcp", addr)
	}
	d := net.Dialer{Control: refuseControl}
	if o.lookup == nil {
		return d.DialContext(ctx, "tcp", addr)
	}
	ips, err := o.lookup(host)
	if err != nil {
		return nil, err
	}
	var last error = errSMTPConnect
	for _, ip := range ips {
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

// dialError names why the connect failed, in fixed words. A refused address, a
// name that does not resolve, and anything else are told apart; the reason the
// network gave is not shown.
func dialError(err error) error {
	var dns *net.DNSError
	switch {
	case errors.Is(err, errSMTPRefused):
		return errSMTPRefused
	case errors.Is(err, errSMTPAddress):
		return errSMTPAddress
	case errors.As(err, &dns):
		return errSMTPNoName
	}
	return errSMTPConnect
}

// tlsError names a failed handshake by its cause, in fixed words.
func tlsError(err error) error {
	var unknown x509.UnknownAuthorityError
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &unknown):
		return errSMTPCertUntrust
	case errors.As(err, &name):
		return errSMTPCertName
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return errSMTPCertExpired
	}
	return errSMTPTLS
}

// smtpReplyError is a stage the server refused. Its text is the stage and the
// reply code, never the server's words: the text is the server's to write, and
// it can carry a banner or a greeting.
type smtpReplyError struct {
	stage string
	code  int
}

func (e *smtpReplyError) Error() string {
	return fmt.Sprintf("SMTP %s: the server replied with code %d", e.stage, e.code)
}

// stageErr names the stage a server refused, with its reply code and never its
// text.
func stageErr(stage string, err error) error {
	var te *textproto.Error
	if errors.As(err, &te) {
		return &smtpReplyError{stage: stage, code: te.Code}
	}
	return fmt.Errorf("SMTP %s failed", stage)
}

// sendMail is net/smtp.SendMail with the TLS rule, the dial guard, and a
// deadline covering the whole conversation.
//
// The TLS rule, in the modes of the configuration:
//
//   - A user name or a password is never sent unencrypted, to any address.
//     auto uses implicit TLS on 465 and STARTTLS otherwise; tls is implicit
//     TLS on any port; starttls requires STARTTLS. If STARTTLS is not offered
//     the send fails, so a man in the middle stripping it costs a failed send.
//   - Without credentials, plain SMTP is allowed only to a private address
//     (loopback, RFC 1918, fc00::/7): an internal relay. STARTTLS is used
//     whenever auto or starttls offers it. none never uses STARTTLS, so it
//     sends plain, and only to a private address, without credentials.
//
// The certificate is always verified against the system roots (or the test's
// pool), and the peer address is refused before anything is said to it when it
// is one no SMTP server lives on.
// sendMail runs one delivery under one budget: o.Timeout from here, covering the
// dial and the whole exchange. Cancellation comes from ctx alone. The outbox
// worker passes a context that ignores cancellation (its settle and send
// contexts are detached), so a shutdown does not stop a queued send; only the
// two admin test sends, whose contexts are the request's, stop when the request
// goes away. Either way the budget ends the send, and the connection is closed
// when ctx ends, which wakes a read or write in progress.
func sendMail(ctx context.Context, o smtpOptions, from, to string, msg []byte) error {
	host, port, err := net.SplitHostPort(o.Addr)
	if err != nil {
		return errSMTPAddress
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	conn, err := connect(ctx, o, host, port)
	if err != nil {
		return err
	}
	err = converse(ctx, o, conn, host, from, to, msg)
	if err != nil && ctx.Err() != nil {
		return errSMTPStopped
	}
	return err
}

// connect dials the server under ctx and applies the peer guard. Its failures
// name the connect, so a dial that ran out of budget is still "could not connect".
func connect(ctx context.Context, o smtpOptions, host, port string) (net.Conn, error) {
	o.at("connect")
	conn, err := dialSMTP(ctx, o, host, port)
	if err != nil {
		return nil, dialError(err)
	}
	if refusedPeer(conn) {
		_ = conn.Close()
		return nil, errSMTPRefused
	}
	return conn, nil
}

// converse is the conversation on an open connection, under the budget ctx
// carries. There is no separate connection deadline: closing the connection when
// ctx ends is the only stop, so the budget and the stop cannot disagree.
func converse(ctx context.Context, o smtpOptions, conn net.Conn, host, from, to string, msg []byte) error {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: o.RootCAs}
	encrypted := o.Implicit
	if o.Implicit {
		o.at("tls")
		tc := tls.Client(conn, tlsCfg)
		if err := tc.Handshake(); err != nil {
			_ = conn.Close()
			return tlsError(err)
		}
		conn = tc
		// Implicit TLS is reported once it holds. The greeting that follows
		// counts as connect, as it does for a plain connection.
		o.at("connect")
		if o.trace != nil {
			o.trace.tls = "implicit"
		}
	}

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return errSMTPGreeting
	}
	defer func() { _ = c.Close() }()

	o.at("tls")
	if !encrypted && o.Mode != admin.SecurityNone {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				var te *textproto.Error
				if errors.As(err, &te) {
					return stageErr("STARTTLS", err)
				}
				return tlsError(err)
			}
			encrypted = true
			if o.trace != nil {
				o.trace.tls = "starttls"
			}
		} else if o.Mode == admin.SecurityStartTLS {
			return errSMTPNoSTARTTLS
		}
	}
	// Plain is allowed only to a private peer, and only without credentials.
	creds := o.User != "" || o.Password.IsSet()
	if !encrypted && (creds || !isPrivateIP(peerIP(conn))) {
		return plainRefused(o.Mode, creds)
	}

	// After STARTTLS: AUTH is often advertised only on the encrypted session.
	// Sending anonymously when credentials are configured would hide a broken
	// relay behind apparent success.
	if o.User != "" {
		o.at("auth")
		if ok, _ := c.Extension("AUTH"); !ok {
			return errSMTPNoAUTH
		}
		if err := c.Auth(smtp.PlainAuth("", o.User, o.Password.Reveal(), host)); err != nil {
			return stageErr("authentication", err)
		}
		if o.trace != nil {
			o.trace.authenticated = true
		}
	}
	o.at("mail_from")
	if err := c.Mail(from); err != nil {
		return stageErr("MAIL FROM", err)
	}
	o.at("rcpt")
	if err := c.Rcpt(to); err != nil {
		// 5.1.1 and 5.1.10 say the mailbox does not exist. Other 5xx answers can
		// be a relay's own misconfiguration (550 5.7.1 "relaying denied"), which
		// an administrator may fix while the mail is still being retried.
		var te *textproto.Error
		if errors.As(err, &te) && te.Code >= 500 && strings.HasPrefix(te.Msg, "5.1.1") {
			return fmt.Errorf("%w: %w", ErrPermanent, stageErr("RCPT TO", err))
		}
		return stageErr("RCPT TO", err)
	}
	o.at("data")
	w, err := c.Data()
	if err != nil {
		return stageErr("DATA", err)
	}
	if _, err := w.Write(msg); err != nil {
		return errSMTPWrite
	}
	if err := w.Close(); err != nil {
		return stageErr("DATA", err)
	}
	// The relay has accepted the message. A failed QUIT must not report a failed
	// send, or the worker sends the same mail again.
	o.at("done")
	_ = c.Quit()
	return nil
}
