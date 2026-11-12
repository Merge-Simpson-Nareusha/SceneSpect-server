//go:build !linux

package media

import "os"

func startWriteback(*os.File, int64, int64) {}

func waitAndDropPageCache(*os.File, int64, int64) {}
