// Package version holds the application version string.
package version

// Version is the application version, reported in the UI footer and by
// GET /api/v1/site.
//
// This literal is what ships: no release build overrides it. The release
// workflow refuses a tag that differs from it, because v1.1.0 went out reporting
// itself as 1.0.1. (scripts/screenshots.sh and local builds may set it with
// -ldflags "-X .../internal/version.Version=...".)
//
// Until the change that precedes a release tag it carries a prerelease suffix,
// so that a beta can be told from the release and its update check sees the
// release as newer. docs/api/openapi.yaml info.version must say the same.
var Version = "1.3.0-beta.2"
