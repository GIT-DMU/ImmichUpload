//go:build unix

package app

import "golang.org/x/sys/unix"

// freeSpace returns how many bytes can still be written to the disk of a folder.
func freeSpace(dir string) (int64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return int64(stat.Bavail) * int64(stat.Bsize), nil
}
