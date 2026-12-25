package usage

import (
	"errors"
	"io/fs"
)

func PhysicalSize(path string, file fs.FileInfo) (int64, error) {
	if file.IsDir() {
		return 0, errors.New("file is dir")
	}
	return platformPhysicalSize(path, file)
}
