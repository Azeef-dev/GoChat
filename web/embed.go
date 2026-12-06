package web

import "embed"

// Static contains the whole frontend, compiled into the Go binary.
//go:embed embed.go
var Static embed.FS