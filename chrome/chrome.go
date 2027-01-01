// Package chrome is the plugin for the person's Chrome, as it is loaded there. See docs/chrome-plugin.md.
package chrome

import "embed"

// ID is what Chrome makes of the key in the manifest. Only a plugin with it may start the helper.
const ID = "pnbfnpfflddfdinkfjcphmafbcbafnjn"

//go:embed manifest.json *.js *.html *.css *.png
var Files embed.FS
