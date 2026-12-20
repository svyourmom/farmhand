// Package website embeds the operator-facing Farmhand documentation site.
package website

import "embed"

//go:embed index.html usage.md style.css
var assets embed.FS

// Assets returns the documentation website filesystem.
func Assets() embed.FS {
	return assets
}
