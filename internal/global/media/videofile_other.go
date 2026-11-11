//go:build !linux

package media

import (
	"errors"
	"os"
)

func openVideoFile(path string) (*os.File, bool, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	return file, false, err
}

// reserveVideoSpace와 diskSpace는 Linux(운영 환경)에서만 동작합니다. 다른 환경에서는 디스크 자리를 미리
// 잡지 않고 여유 공간도 확인하지 않습니다.
func reserveVideoSpace(*os.File, int64) error { return nil }

func diskSpace(string) (uint64, uint64, error) { return 0, 0, errors.ErrUnsupported }
