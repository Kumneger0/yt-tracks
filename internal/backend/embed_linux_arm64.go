//go:build linux && arm64

package backend

import "embed"

//go:embed all:binaries/linux_arm64
var embeddedBackendFS embed.FS
