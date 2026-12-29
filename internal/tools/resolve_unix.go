//go:build !windows

package tools

import (
	"os"
	"path/filepath"
)

func resolvePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		// Abs and Join would clean away link/.. before following the link.
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = wd + string(os.PathSeparator) + path
	}
	return filepath.EvalSymlinks(path)
}
