//go:build darwin

package media

import "golang.org/x/sys/unix"

func diskSpace(directory string) (diskCapacity, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(directory, &stat); err != nil {
		return diskCapacity{}, err
	}
	block := uint64(stat.Bsize)
	return diskCapacity{stat.Bavail * block, stat.Blocks * block, stat.Ffree, stat.Files, block}, nil
}
