//go:build !linux && !windows

package usage

import "syscall"

func allocationUnit(stat *syscall.Statfs_t) uint64 {
	// macOS 的 Statfs_t 没有 Frsize 字段。
	return uint64(stat.Bsize)
}
