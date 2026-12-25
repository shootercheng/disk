//go:build !windows

package usage

import (
	"io/fs"
	"syscall"
)

// platformPhysicalSize 利用 stat.st_blocks（POSIX 规定单位为 512 字节）计算物理占用。
// 稀疏文件的空洞不会被计入，效果与 du 一致。
func platformPhysicalSize(_ string, info fs.FileInfo) (int64, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		// 极端平台（如 Plan 9 / js-wasm）回退到逻辑大小
		return info.Size(), nil
	}
	return int64(st.Blocks) * 512, nil
}
