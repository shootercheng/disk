package usage

import "syscall"

func allocationUnit(stat *syscall.Statfs_t) uint64 {
	// Linux 的实际分配单位为 Frsize，为零时回退到 Bsize。
	if stat.Frsize != 0 {
		return uint64(stat.Frsize)
	}
	return uint64(stat.Bsize)
}
