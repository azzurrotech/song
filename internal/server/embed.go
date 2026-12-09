// Package server wires the song HTTP API and built-in dashboard together.
package server

import "embed"

// assets holds the built-in dashboard UI (served from the binary itself).
//
//go:embed web templates
var assets embed.FS
