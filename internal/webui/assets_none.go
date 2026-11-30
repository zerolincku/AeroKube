//go:build !embed_ui

package webui

import "io/fs"

func embeddedFileSystem() (fs.FS, bool, error) {
	return nil, false, nil
}
