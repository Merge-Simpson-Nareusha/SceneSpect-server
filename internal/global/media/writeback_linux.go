package media

import (
	"os"

	"golang.org/x/sys/unix"
)

// 실패해도 일반 쓰기와 같아질 뿐이므로 오류는 무시합니다(예: sync_file_range를 지원하지 않는 파일 시스템).

func startWriteback(file *os.File, offset, length int64) {
	control(file, func(fd int) { _ = unix.SyncFileRange(fd, offset, length, unix.SYNC_FILE_RANGE_WRITE) })
}

func waitAndDropPageCache(file *os.File, offset, length int64) {
	control(file, func(fd int) {
		const flags = unix.SYNC_FILE_RANGE_WAIT_BEFORE | unix.SYNC_FILE_RANGE_WRITE | unix.SYNC_FILE_RANGE_WAIT_AFTER
		if unix.SyncFileRange(fd, offset, length, flags) == nil {
			_ = unix.Fadvise(fd, offset, length, unix.FADV_DONTNEED)
		}
	})
}

func control(file *os.File, fn func(fd int)) {
	if raw, err := file.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) { fn(int(fd)) })
	}
}
