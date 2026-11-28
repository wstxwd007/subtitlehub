package webui

import (
	"embed"
	"io/fs"
	"strings"
)

// assets contains the production Svelte bundle. The placeholder makes normal
// Go tooling work before the first frontend build.
//
//go:embed all:dist
var assets embed.FS

func Assets() fs.FS {
	root, err := fs.Sub(assets, "dist")
	if err != nil {
		panic(err)
	}
	return root
}

// BundleID returns the fingerprinted JavaScript filename referenced by the
// embedded entry point. It lets the browser prove that the page it is running
// belongs to the same embedded bundle as the service process.
func BundleID() string {
	content, err := assets.ReadFile("dist/index.html")
	if err != nil {
		return ""
	}
	const marker = `src="/assets/`
	text := string(content)
	start := strings.Index(text, marker)
	if start < 0 {
		return ""
	}
	start += len(marker)
	end := strings.IndexByte(text[start:], '"')
	if end < 0 {
		return ""
	}
	return text[start : start+end]
}
