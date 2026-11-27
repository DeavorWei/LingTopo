package lingtopo

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var embeddedWebFS embed.FS

// GetWebDistFS returns the embedded frontend dist filesystem.
func GetWebDistFS() (fs.FS, error) {
	return fs.Sub(embeddedWebFS, "web/dist")
}
