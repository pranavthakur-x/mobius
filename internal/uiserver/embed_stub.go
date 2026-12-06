//go:build !embed_ui

package uiserver

import "io/fs"

func embeddedStaticFS() fs.FS {
	return nil
}
