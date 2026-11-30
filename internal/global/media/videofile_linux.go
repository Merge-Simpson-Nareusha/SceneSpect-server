package media

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// openVideoFile은 영상 임시 파일을 O_DIRECT로 엽니다. 파일 시스템이 지원하지 않으면 일반 모드로 엽니다.
func openVideoFile(path string) (*os.File, bool, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_DIRECT, 0o640)
	if err == nil {
		return file, true, nil
	}
	if !errors.Is(err, syscall.EINVAL) {
		return nil, false, err
	}
	file, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	return file, false, err
}

// reserveVideoSpace는 분할 업로드 임시 파일에 size바이트 자리를 미리 잡습니다(fallocate).
// 디스크가 모자라면 ErrVideoStorageFull을 돌려줍니다. 미리 잡기를 지원하지 않는 파일 시스템에서는
// 아무것도 하지 않으며, 그때는 지금처럼 쓴 만큼만 디스크를 차지합니다.
func reserveVideoSpace(file *os.File, size int64) error {
	raw, err := file.SyscallConn()
	if err != nil {
		return err
	}
	var allocateErr error
	if err := raw.Control(func(fd uintptr) { allocateErr = unix.Fallocate(int(fd), 0, 0, size) }); err != nil {
		return err
	}
	switch {
	case allocateErr == nil:
		return nil
	case errors.Is(allocateErr, unix.ENOSPC):
		return ErrVideoStorageFull
	case errors.Is(allocateErr, unix.EOPNOTSUPP), errors.Is(allocateErr, unix.ENOSYS):
		return nil
	default:
		return allocateErr
	}
}

// diskSpace는 directory가 있는 파일 시스템에서 일반 사용자가 쓸 수 있는 바이트와 전체 바이트를 돌려줍니다.
func diskSpace(directory string) (diskCapacity, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(directory, &stat); err != nil {
		return diskCapacity{}, err
	}
	block := uint64(stat.Bsize)
	return diskCapacity{stat.Bavail * block, stat.Blocks * block, stat.Ffree, stat.Files, block}, nil
}
