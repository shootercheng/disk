package usage

import (
	"errors"
	"io/fs"
)

var ErrIsDir = errors.New("path is a directory")

type SizeProvider interface {
	Size(path string, file fs.FileInfo) (int64, error)
}

type LogicalUsage struct{}

func (*LogicalUsage) Size(_ string, file fs.FileInfo) (int64, error) {
	return file.Size(), nil
}

type PhysicalUsage struct{}

func (*PhysicalUsage) Size(path string, file fs.FileInfo) (int64, error) {
	return PhysicalSize(path, file)
}

func PhysicalSize(path string, file fs.FileInfo) (int64, error) {
	if file.IsDir() {
		return 0, ErrIsDir
	}
	return platformPhysicalSize(path, file)
}
