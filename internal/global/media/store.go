package media

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/google/uuid"
	"golang.org/x/sync/semaphore"
)

const (
	maxImagePixels int64 = 12_000_000
	// 가장 큰 디코딩 결과(16비트 RGBA PNG)는 화소당 8바이트입니다. 예산은 최소 이 크기 이상이어야
	// 허용된 이미지가 영원히 대기하지 않습니다.
	maxDecodedImageBytes = maxImagePixels * 8
	// 동시 디코딩 메모리 예산의 상한입니다. 컨테이너 메모리 상한이 있으면 그 1/3 이하로 줄입니다.
	defaultImageDecodeBudget int64 = 192 << 20
	// multipart.Part는 한 번에 최대 4KB 정도만 돌려주므로, 그대로 파일에 쓰면 90MB 영상에
	// 2만 번 넘는 write 시스템 콜이 발생합니다. 256KB 단위로 모아 씁니다.
	videoWriteBufferSize = 256 << 10
)

// videoWriters는 영상 업로드마다 256KB 버퍼를 새로 할당하지 않도록 재사용합니다.
var videoWriters = sync.Pool{New: func() any { return bufio.NewWriterSize(nil, videoWriteBufferSize) }}

// pngBufferPool은 PNG 인코더 내부 버퍼(zlib, 행 버퍼)를 요청 간에 재사용합니다.
type pngBufferPool struct{ pool sync.Pool }

func (p *pngBufferPool) Get() *png.EncoderBuffer {
	buffer, _ := p.pool.Get().(*png.EncoderBuffer)
	return buffer
}

func (p *pngBufferPool) Put(buffer *png.EncoderBuffer) { p.pool.Put(buffer) }

var pngEncoder = png.Encoder{BufferPool: &pngBufferPool{}}

var (
	ErrInvalidImage  = errors.New("invalid image")
	ErrInvalidVideo  = errors.New("invalid MP4 video")
	ErrVideoTooLarge = errors.New("video exceeds configured size limit")
)

type Store struct {
	directory     string
	maxBytes      int64
	maxVideoBytes int64
	// decodeBudget은 동시에 디코딩 중인 이미지들의 예상 메모리 합계를 제한합니다.
	// 화소 수만으로는 JPEG(약 1.5~3바이트/화소)와 16비트 PNG(8바이트/화소)의 차이가 5배 이상이라
	// 요청 개수로 제한하면 최악의 경우 CPU 수 × 96MB까지 치솟습니다. 바이트 단위로 묶어 상한을 고정합니다.
	decodeBudget *semaphore.Weighted
	budgetBytes  int64
	// imageSlots는 디코딩이 CPU 작업이므로 CPU 수 이상 동시에 실행하지 않도록 제한합니다.
	imageSlots chan struct{}
}

func NewStore(directory string, maxBytes, maxVideoBytes int64) (*Store, error) {
	if directory == "" || maxBytes <= 0 || maxVideoBytes <= 0 {
		return nil, errors.New("media storage directory and size limits are required")
	}
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	budget := imageDecodeBudget(debug.SetMemoryLimit(-1))
	return &Store{
		directory:     absolute,
		maxBytes:      maxBytes,
		maxVideoBytes: maxVideoBytes,
		decodeBudget:  semaphore.NewWeighted(budget),
		budgetBytes:   budget,
		imageSlots:    make(chan struct{}, max(2, runtime.GOMAXPROCS(0))),
	}, nil
}

// imageDecodeBudget은 Go 메모리 상한(GOMEMLIMIT)의 1/3을 디코딩 예산으로 쓰되,
// 192MB를 넘지 않고 가장 큰 단일 이미지는 항상 처리할 수 있도록 맞춥니다.
func imageDecodeBudget(memoryLimit int64) int64 {
	budget := defaultImageDecodeBudget
	if memoryLimit > 0 && memoryLimit < math.MaxInt64 {
		budget = min(budget, memoryLimit/3)
	}
	return max(budget, maxDecodedImageBytes)
}

// decodedImageBytes는 디코딩 결과 이미지가 차지할 메모리를 헤더 정보만으로 추정합니다.
func decodedImageBytes(config image.Config) int64 {
	var bytesPerPixel int64
	switch config.ColorModel {
	case color.GrayModel:
		bytesPerPixel = 1
	case color.Gray16Model:
		bytesPerPixel = 2
	case color.YCbCrModel:
		// 크로마 서브샘플링(4:2:0이면 1.5바이트)은 헤더로 알 수 없어 최악인 4:4:4로 잡습니다.
		bytesPerPixel = 3
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel:
		bytesPerPixel = 4
	case color.RGBA64Model, color.NRGBA64Model:
		bytesPerPixel = 8
	default:
		if _, paletted := config.ColorModel.(color.Palette); paletted {
			bytesPerPixel = 1
		} else {
			bytesPerPixel = 8
		}
	}
	return int64(config.Width) * int64(config.Height) * bytesPerPixel
}

func (s *Store) MaxBytes() int64 { return s.maxBytes }

func (s *Store) MaxVideoBytes() int64 { return s.maxVideoBytes }

// Save accepts only fully decodable JPEG and PNG files. Re-encoding strips
// embedded metadata such as EXIF location and prevents user supplied filenames
// or MIME headers from controlling the served file type.
func (s *Store) Save(ctx context.Context, input []byte) (string, error) {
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
	// 헤더 검증은 가볍게 먼저 끝내고, 메모리를 많이 쓰는 디코딩·인코딩 구간만 예산과 슬롯으로 제한합니다.
	// 항상 예산 → 슬롯 순서로 잡아 교착 상태가 생기지 않습니다.
	weight := min(decodedImageBytes(config), s.budgetBytes)
	if err := s.decodeBudget.Acquire(ctx, weight); err != nil {
		return "", err
	}
	defer s.decodeBudget.Release(weight)
	select {
	case s.imageSlots <- struct{}{}:
		defer func() { <-s.imageSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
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
		encodeErr = pngEncoder.Encode(file, decoded)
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

	file := &writeBehindFile{file: temporary}
	writer := videoWriters.Get().(*bufio.Writer)
	writer.Reset(file)
	// writeBehindFile은 io.ReaderFrom이 아니므로 bufio.Writer.ReadFrom이 입력을 자기 버퍼에 바로
	// 읽어 들입니다. io.Copy의 32KB 중간 버퍼를 거치는 복사가 한 번 줄어듭니다.
	written, err := writer.ReadFrom(io.LimitReader(input, s.maxVideoBytes+1))
	if err == nil {
		err = writer.Flush()
	}
	writer.Reset(nil)
	videoWriters.Put(writer)
	file.finish()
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
