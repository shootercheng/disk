//go:build windows

package usage

import (
	"io/fs"
	"syscall"
	"unsafe"
)

var (
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procGetCompressedFileSizeW = kernel32.NewProc("GetCompressedFileSizeW")
)

// platformPhysicalSize 调用 GetCompressedFileSizeW。
// 该 API 返回文件在卷上实际分配的大小：
//   - 对 NTFS 压缩文件返回压缩后大小
//   - 对稀疏文件忽略空洞
//   - 对普通文件返回 AllocationSize（所有已分配簇之和）
func platformPhysicalSize(path string, info fs.FileInfo) (int64, error) {
	if info.IsDir() {
		return 0, nil
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var high uint32
	low, _, callErr := procGetCompressedFileSizeW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&high)),
	)
	// 返回低 32 位为 0xFFFFFFFF 表示失败
	if uint32(low) == 0xFFFFFFFF {
		if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
			return 0, errno
		}
		return 0, syscall.EINVAL
	}
	return int64(high)<<32 | int64(uint32(low)), nil
}
