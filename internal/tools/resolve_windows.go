//go:build windows

package tools

import "path/filepath"

func resolvePath(path string) (string, error) {
	// Match Windows' handling of drive-relative paths and dot components.
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
