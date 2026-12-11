package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"image"
	_ "image/jpeg" // image.DecodeConfig가 JPEG·PNG 헤더를 읽도록 등록합니다.
	_ "image/png"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	// videoRate가 nil이 아니면 모든 영상 업로드의 디스크 쓰기 속도 합계를 제한합니다.
	videoRate    *byteRateLimiter
	videoStorage *VideoStorage
}

func NewStore(directory string, maxBytes, maxVideoBytes int64, signingSecret []byte, videoStorage *VideoStorage) (*Store, error) {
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
		videoStorage:  videoStorage,
	}, nil
}

func (s *Store) MaxBytes() int64 { return s.maxBytes }

func (s *Store) MaxVideoBytes() int64 { return s.maxVideoBytes }

// SetVideoUploadRate는 모든 영상 업로드를 합친 저장 속도 상한(바이트/초)을 정합니다. 0이면 제한하지 않습니다.
// 서버 시작 시 업로드를 받기 전에 한 번 호출합니다.
func (s *Store) SetVideoUploadRate(bytesPerSecond int64) {
	s.videoRate = nil
	if bytesPerSecond > 0 {
		s.videoRate = newByteRateLimiter(bytesPerSecond)
	}
}

// Save는 JPEG·PNG 이미지를 검증하고 메타데이터(EXIF 위치 정보 등)를 제거해 저장합니다.
// 디코딩·재인코딩 없이 메타데이터 구간만 빼므로 화소는 원본과 같습니다(jpegclean.go, pngclean.go).
// 저장 파일 확장자는 내용으로 판별한 형식으로 정하므로, 사용자가 보낸 파일 이름이나 MIME 헤더가
// 응답 Content-Type을 바꿀 수 없습니다.
func (s *Store) Save(ctx context.Context, owner string, input []byte) (string, error) {
	if int64(len(input)) == 0 || int64(len(input)) > s.maxBytes {
		return "", ErrInvalidImage
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(input))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > maxImagePixels {
		return "", ErrInvalidImage
	}
	var segments [][]byte
	var ok bool
	var extension string
	switch format {
	case "jpeg":
		segments, ok = jpegSegments(input)
		extension = ".jpg"
	case "png":
		segments, ok = pngChunks(input)
		extension = ".png"
	}
	if !ok {
		return "", ErrInvalidImage
	}
	filename := uuid.NewString() + extension
	if s.videoStorage == nil {
		if err := writeImageFile(filepath.Join(s.directory, filename), segments); err != nil {
			return "", err
		}
	} else if err := s.saveManagedImage(ctx, owner, filename, segments); err != nil {
		return "", err
	}
	return "/media/" + filename, nil
}

// writeImageFile은 새 파일을 채우고 쓰지 못한 파일을 정리합니다.
func writeImageFile(path string, segments [][]byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	for _, segment := range segments {
		if _, err := file.Write(segment); err != nil {
			_ = file.Close()
			_ = os.Remove(path)
			return err
		}
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// SaveVideo streams an MP4 file to local storage without buffering the video in memory.
// 입력은 io.WriterTo로 받아 읽기 버퍼에서 파일로 바로 씁니다. io.Reader라면 bufio.NewReader로 감싸
// 넘길 수 있습니다(bufio.Reader도 io.WriterTo입니다).
func (s *Store) SaveVideo(ctx context.Context, owner string, contentLength int64, input io.WriterTo) (string, int64, error) {
	size := s.maxVideoBytes
	if contentLength > 0 {
		size = min(size, contentLength)
	}
	id, temporaryPath, err := s.beginVideo(ctx, owner, size, ".video-")
	if err != nil {
		return "", 0, err
	}
	published := false
	defer func() {
		if !published {
			s.cancelVideo(id, temporaryPath)
		}
	}()
	temporary, direct, err := openVideoFile(temporaryPath)
	if err != nil {
		return "", 0, err
	}

	var sink videoSink = &writeBehindFile{file: temporary}
	if direct {
		sink = &directFile{file: temporary}
	}
	// 입력(영상 multipart 파트)이 자기 읽기 버퍼를 그대로 넘겨주므로 중간 버퍼 없이 파일 쪽으로 씁니다.
	header := &headerRecorder{writer: sink}
	var target io.Writer = header
	if s.videoRate != nil {
		target = rateLimitedWriter{writer: header, limiter: s.videoRate}
	}
	written, err := input.WriteTo(&limitedWriter{writer: target, remaining: size + 1})
	if errors.Is(err, errWriteLimit) {
		err = nil
	}
	if finishErr := sink.finish(); err == nil {
		err = finishErr
	}
	closeErr := temporary.Close()
	switch {
	case err != nil:
		return "", 0, err
	case written < int64(len(header.bytes)):
		return "", 0, ErrInvalidVideo
	case written > size:
		return "", written, ErrVideoTooLarge
	case string(header.bytes[4:8]) != "ftyp":
		return "", 0, ErrInvalidVideo
	case closeErr != nil:
		return "", 0, closeErr
	}

	published, err = s.finishVideo(ctx, id, temporaryPath, written)
	if err != nil {
		return "", 0, err
	}
	return videoURL(id), written, nil
}

func (s *Store) beginVideo(ctx context.Context, owner string, size int64, legacyPrefix string) (id, path string, err error) {
	id = uuid.NewString()
	if s.videoStorage == nil {
		return id, filepath.Join(s.directory, legacyPrefix+id+".tmp"), nil
	}
	if err := s.videoStorage.reserve(ctx, s.directory, id, owner, size); err != nil {
		return "", "", err
	}
	return id, managedVideoTemp(s.directory, id), nil
}

func (s *Store) finishVideo(ctx context.Context, id, temporaryPath string, size int64) (bool, error) {
	published := false
	publish := func() error {
		err := os.Rename(temporaryPath, videoFile(s.directory, id))
		published = err == nil
		return err
	}
	if s.videoStorage == nil {
		err := publish()
		return published, err
	}
	err := s.videoStorage.finish(ctx, id, size, publish)
	// If commit failed after rename, the tracked reservation still allows
	// cleanup to reconcile the final file without releasing its quota early.
	return published, err
}

func (s *Store) cancelVideo(id, temporaryPath string) {
	if err := removeIfPresent(temporaryPath); err != nil {
		log.Printf("media: remove temporary video: %v", err)
		return
	}
	if s.videoStorage == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.videoStorage.pool.Exec(ctx, `DELETE FROM media_video_uploads WHERE id=$1 AND NOT completed`, id); err != nil {
		log.Printf("media: cancel video reservation: %v", err)
	}
}

// videoSink는 영상 내용을 파일에 쓰고, finish에서 남은 데이터를 마무리합니다.
type videoSink interface {
	io.Writer
	finish() error
}

// headerRecorder는 처음 12바이트(MP4 ftyp 박스 헤더)를 기억해, 파일을 다시 읽지 않고 형식을 검사합니다.
type headerRecorder struct {
	writer io.Writer
	bytes  [12]byte
	filled int
}

func (h *headerRecorder) Write(p []byte) (int, error) {
	if h.filled < len(h.bytes) {
		h.filled += copy(h.bytes[h.filled:], p)
	}
	return h.writer.Write(p)
}

var errWriteLimit = errors.New("write limit reached")

// limitedWriter는 remaining 바이트까지만 쓰고, 넘치면 errWriteLimit을 돌려 읽기를 멈추게 합니다.
type limitedWriter struct {
	writer    io.Writer
	remaining int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) <= w.remaining {
		n, err := w.writer.Write(p)
		w.remaining -= int64(n)
		return n, err
	}
	n, err := w.writer.Write(p[:w.remaining])
	w.remaining -= int64(n)
	if err == nil {
		err = errWriteLimit
	}
	return n, err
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

// OpenVideo opens a stored project version by its internal media URL.
func (s *Store) OpenVideo(value string) (*os.File, error) {
	_, filename, err := parseVideoURL(value)
	if err != nil {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(s.directory, filename))
}

func (s *Store) Path(filename string) (string, error) {
	if !validFilename(filename) {
		return "", os.ErrNotExist
	}
	return filepath.Join(s.directory, filename), nil
}
