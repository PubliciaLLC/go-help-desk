package attachment

import (
	"strings"

	"github.com/gabriel-vasile/mimetype"
)

// textExt is the set of extensions a person uses when they mean "this is
// text": the ones whose legitimate contents carry no signature of any kind.
var textExt = map[string]bool{
	".txt": true,
	".log": true,
	".csv": true,
	".md":  true,
}

// isInertText reports whether a detected media type is text that displays rather
// than runs: its ancestry in the detector's tree passes through text/plain. Ask the
// detector; do not replace this with a list of extensions, media types or +json /
// +xml endings, each of which flagged ordinary files or passed a ZIP. text/html is
// in on purpose: the file's name decides what opens it, and attachments are only
// ever downloads (TestIsMismatch_StructuredJSONAndXMLAreTextUnderATextName,
// TestIsMismatch_AnArchiveUnderATextNameIsStillAContradiction; DESIGN.md, #165).
func isInertText(mediaType string) bool {
	m := mimetype.Lookup(mediaType)
	if m == nil {
		// A name the tree does not hold. Only reachable if this is called
		// with something Detect did not produce, since Detect's answers all
		// come from the tree. text/* is text by definition whatever the tree
		// knows, and anything else we cannot vouch for.
		return strings.HasPrefix(mediaType, "text/")
	}
	for ; m != nil; m = m.Parent() {
		if m.Is("text/plain") {
			return true
		}
	}
	return false
}

// IsTextExtension reports whether an extension means "this is text". Exported so
// the upload handler shares this list: a file named as text is never wrapped or
// refused for its content, because the name decides how it opens
// (TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped).
func IsTextExtension(ext string) bool {
	return textExt[normaliseExt(ext)]
}

// IsMismatch reports whether content contradicts the upload's extension. What
// happens to a mismatch is the upload handler's choice: some are refused (415)
// by default (TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap).
// Only three rules relax the comparison (TestIsMismatch): .jpeg is .jpg; a text
// extension matches any inert text; content the detector cannot place under a
// text extension is not a mismatch (under a binary one it is). If an ordinary
// file still fires, widen a rule; do not soften the flag, or staff learn to
// click past it.
func IsMismatch(claimedExt, detectedExt, detectedMIME string) bool {
	claimed := normaliseExt(claimedExt)
	detected := normaliseExt(detectedExt)

	// A file with no extension claims nothing, so there is nothing to confirm.
	if claimed == "" {
		return true
	}
	// Rule 3: content the detector cannot place under a text name is not deception.
	// Test the media type, not the extension: the library has no extension for seven
	// types it does recognise (ELF, OLE2 and others), and testing the empty extension
	// would pass those under a .txt name
	// (TestIsMismatch_UnrecognisedIsAboutTheMediaTypeNotTheExtension).
	if detectedMIME == "application/octet-stream" {
		return !textExt[claimed]
	}
	if claimed == detected {
		return false
	}
	return !(textExt[claimed] && isInertText(detectedMIME))
}

// normaliseExt lowercases an extension, gives it the leading dot the rest of
// this package assumes, and collapses the one synonym. A pure function that
// cannot be called wrongly is worth four lines.
func normaliseExt(ext string) string {
	e := strings.ToLower(ext)
	if e == "" {
		return ""
	}
	if !strings.HasPrefix(e, ".") {
		e = "." + e
	}
	if e == ".jpeg" {
		return ".jpg"
	}
	return e
}
