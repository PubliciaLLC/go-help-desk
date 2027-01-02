// Package ui embeds the compiled React SPA. This file names the files the web
// server must never serve, even when a request asks for one by name.
package ui

import (
	"path"
	"strings"
)

// restrictedExts are the extensions of files that hold secrets, data, backups,
// logs or build internals (source maps reveal the source the bundle was built from).
var restrictedExts = map[string]bool{
	".env": true, ".pem": true, ".key": true, ".crt": true, ".p12": true, ".pfx": true,
	".sql": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".bak": true, ".log": true,
	".map": true, ".zip": true, ".gz": true,
}

// restrictedNames are whole file names of the same kind, compared in lower case.
var restrictedNames = map[string]bool{
	"id_rsa": true, "id_dsa": true, "id_ecdsa": true, "id_ed25519": true,
	"dockerfile": true, ".htpasswd": true, "compose.yml": true, "compose.yaml": true,
}

// RestrictedFile reports whether the last element of name is of a restricted
// kind: a restricted extension, a restricted name, or a docker-compose*.yml or
// docker-compose*.yaml file. It does not look at the other elements; a dotfile
// is refused by its callers, which check every element.
func RestrictedFile(name string) bool {
	base := strings.ToLower(path.Base(name))
	if restrictedNames[base] || restrictedExts[path.Ext(base)] {
		return true
	}
	return strings.HasPrefix(base, "docker-compose") && (strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml"))
}
