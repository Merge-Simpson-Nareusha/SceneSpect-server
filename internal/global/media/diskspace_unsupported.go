//go:build !linux && !darwin

package media

import "errors"

func diskSpace(string) (diskCapacity, error) { return diskCapacity{}, errors.ErrUnsupported }
