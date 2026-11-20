//go:build !linux

package media

import "os"

func openVideoFile(path string) (*os.File, bool, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	return file, false, err
}

// 디스크 선할당은 Linux에서 수행합니다.
func reserveVideoSpace(*os.File, int64) error { return nil }
