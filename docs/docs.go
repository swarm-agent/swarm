// Package docs has the pages that Swarm itself needs.
package docs

import _ "embed"

// Avatar says how to write a character. The companion reads it before it does.
//
//go:embed avatar.md
var Avatar string
