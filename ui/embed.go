// Package ui holds the built dashboard that smelt serve hands to browsers.
// dist is committed so that `go install` needs no Node toolchain; rebuild it
// with `just ui` after changing anything under ui/src.
package ui

import "embed"

//go:embed dist
var Dist embed.FS
