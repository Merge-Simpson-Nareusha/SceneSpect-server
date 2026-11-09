package media

import (
	"errors"
	"os"
	"syscall"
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
