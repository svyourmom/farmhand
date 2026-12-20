// Package docs embeds the normative Farmhand technical contract.
package docs

import "embed"

//go:embed technical-contract.md
var contract embed.FS

// Contract returns the technical contract file.
func Contract() embed.FS {
	return contract
}
