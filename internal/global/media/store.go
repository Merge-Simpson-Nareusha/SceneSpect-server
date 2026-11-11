package media

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

const maxImagePixels int64 = 12_000_000

var (
	ErrInvalidImage  = errors.New("invalid image")
	ErrInvalidVideo  = errors.New("invalid MP4 video")
	ErrVideoTooLarge = errors.New("video exceeds configured size limit")
)

type Store struct {
	directory     string
	maxBytes      int64
	maxVideoBytes int64
	signingKey    []byte
}

func NewStore(directory string, maxBytes, maxVideoBytes int64, signingSecret []byte) (*Store, error) {
	if directory == "" || maxBytes <= 0 || maxVideoBytes <= 0 || len(signingSecret) < 32 {
		return nil, errors.New("media storage directory, size limits and a 32-byte signing secret are required")
	}
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	deriver := hmac.New(sha256.New, signingSecret)
	_, _ = deriver.Write([]byte("SceneSpect media video URL signing v1"))
	return &Store{
		directory:     absolute,
		maxBytes:      maxBytes,
		maxVideoBytes: maxVideoBytes,
		signingKey:    deriver.Sum(nil),
	}, nil
}

func (s *Store) MaxBytes() int64 { return s.maxBytes }

func (s *Store) MaxVideoBytes() int64 { return s.maxVideoBytes }

// Save accepts only fully decodable JPEG and PNG files. Re-encoding strips
// embedded metadata such as EXIF location and prevents user supplied filenames
// or MIME headers from controlling the served file type.
func (s *Store) Save(input []byte) (string, error) {
	if int64(len(input)) == 0 || int64(len(input)) > s.maxBytes {
		return "", ErrInvalidImage
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(input))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > maxImagePixels {
		return "", ErrInvalidImage
	}
	if format != "jpeg" && format != "png" {
		return "", ErrInvalidImage
	}
	decoded, decodedFormat, err := image.Decode(bytes.NewReader(input))
	if err != nil || decodedFormat != format {
		return "", ErrInvalidImage
	}
	extension := ".jpg"
	if format == "png" {
		extension = ".png"
	}
	filename := uuid.NewString() + extension
	path := filepath.Join(s.directory, filename)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return "", err
	}
	encodeErr := error(nil)
	if format == "jpeg" {
		encodeErr = jpeg.Encode(file, decoded, &jpeg.Options{Quality: 90})
	} else {
		encodeErr = png.Encode(file, decoded)
	}
	closeErr := file.Close()
	if encodeErr != nil {
		_ = os.Remove(path)
		return "", encodeErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return "", closeErr
	}
	return "/media/" + filename, nil
}

// SaveVideo streams an MP4 file to local storage without buffering the video in memory.
func (s *Store) SaveVideo(input io.Reader) (string, int64, error) {
	temporary, err := os.CreateTemp(s.directory, ".video-*.tmp")
	if err != nil {
		return "", 0, err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)

	written, err := io.Copy(temporary, io.LimitReader(input, s.maxVideoBytes+1))
	if err != nil {
		_ = temporary.Close()
		return "", 0, err
	}
	if written == 0 || written < 12 {
		_ = temporary.Close()
		return "", 0, ErrInvalidVideo
	}
	if written > s.maxVideoBytes {
		_ = temporary.Close()
		return "", written, ErrVideoTooLarge
	}
	var header [12]byte
	if _, err := temporary.ReadAt(header[:], 0); err != nil || string(header[4:8]) != "ftyp" {
		_ = temporary.Close()
		return "", 0, ErrInvalidVideo
	}
	if err := temporary.Close(); err != nil {
		return "", 0, err
	}

	filename := uuid.NewString() + ".mp4"
	path := filepath.Join(s.directory, filename)
	if err := os.Rename(temporaryPath, path); err != nil {
		return "", 0, err
	}
	return "/media/" + filename, written, nil
}

func (s *Store) RemoveURL(value string) error {
	const prefix = "/media/"
	if !strings.HasPrefix(value, prefix) {
		return os.ErrNotExist
	}
	path, err := s.Path(strings.TrimPrefix(value, prefix))
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func validFilename(value string) bool {
	if strings.HasSuffix(value, ".jpg") || strings.HasSuffix(value, ".png") {
		_, err := uuid.Parse(strings.TrimSuffix(strings.TrimSuffix(value, ".jpg"), ".png"))
		return err == nil && filepath.Base(value) == value
	}
	if strings.HasSuffix(value, ".mp4") {
		_, err := uuid.Parse(strings.TrimSuffix(value, ".mp4"))
		return err == nil && filepath.Base(value) == value
	}
	return false
}

func (s *Store) Path(filename string) (string, error) {
	if !validFilename(filename) {
		return "", os.ErrNotExist
	}
	return filepath.Join(s.directory, filename), nil
}
