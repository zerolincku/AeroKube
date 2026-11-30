//go:build embed_ui

package webui

import (
	"embed"
	"io/fs"
)

//go:embed dist dist/*
var embeddedDist embed.FS

func embeddedFileSystem() (fs.FS, bool, error) {
	subFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return nil, false, err
	}
	return subFS, true, nil
}
