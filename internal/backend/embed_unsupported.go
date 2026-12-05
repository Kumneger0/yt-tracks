//go:build !(linux && amd64) && !(linux && arm64) && !(darwin && arm64) && !(windows && amd64)

package backend

import "embed"

var embeddedBackendFS embed.FS
