package media

import (
	"os"
	"sync"
	"unsafe"
)

const (
	// directBlockSize는 O_DIRECT 쓰기에서 버퍼 주소·쓰기 크기·파일 위치가 맞춰야 하는 단위입니다.
	// 대부분의 디스크 논리 블록(512B 또는 4KB)을 모두 만족하도록 4KB로 맞춥니다.
	directBlockSize = 4 << 10
	// directChunkSize만큼 모아서 한 번에 디스크로 보냅니다. 업로드당 메모리가 이 크기로 고정됩니다.
	directChunkSize = 512 << 10
)

// # 영상 페이지 캐시 우회 쓰기 기능 (O_DIRECT)
//
// 일반 쓰기는 데이터를 커널 페이지 캐시에 한 번 더 복사하고, 커널이 그 캐시를 관리·기록·회수합니다.
// 영상처럼 한 번 쓰고 바로 다시 읽지 않는 큰 파일에서는 이 작업이 CPU의 상당 부분을 차지하고,
// 캐시가 컨테이너 메모리로도 계산됩니다. O_DIRECT로 열면 정렬된 512KB 버퍼에서 디스크로 바로 보내므로
// 페이지 캐시 복사·관리 비용과 메모리가 모두 사라지고, 업로드당 메모리는 이 버퍼 512KB로 고정됩니다.
// 측정(512MB 컨테이너): 1GiB당 CPU 약 45% 감소, 동시 32개에서 파일 캐시 166MB → 9MB.
// O_DIRECT를 지원하지 않는 환경(macOS, tmpfs 등)에서는 writeBehindFile을 씁니다.
type directFile struct {
	file    *os.File
	buffer  *alignedBuffer
	used    int
	flushed int64
}

func (d *directFile) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n := copy(d.buffer.bytes[d.used:], p)
		d.used += n
		total += n
		p = p[n:]
		if d.used == directChunkSize {
			if err := d.writeBuffered(directChunkSize); err != nil {
				return total, err
			}
		}
	}
	return total, nil
}

func (d *directFile) writeBuffered(size int) error {
	_, err := d.file.Write(d.buffer.bytes[:size])
	d.flushed += int64(size)
	d.used = 0
	return err
}

// finish는 마지막 조각을 블록 크기로 0을 채워 쓴 뒤, 파일을 실제 길이로 자릅니다.
func (d *directFile) finish() error {
	defer d.release()
	if d.used == 0 {
		return nil
	}
	length := d.flushed + int64(d.used)
	padded := (d.used + directBlockSize - 1) &^ (directBlockSize - 1)
	clear(d.buffer.bytes[d.used:padded])
	if err := d.writeBuffered(padded); err != nil {
		return err
	}
	return d.file.Truncate(length)
}

func (d *directFile) release() {
	if d.buffer != nil {
		directBuffers.Put(d.buffer)
		d.buffer = nil
	}
}

type alignedBuffer struct{ bytes []byte }

// directBuffers는 업로드마다 정렬 버퍼를 새로 할당하지 않도록 재사용합니다.
var directBuffers = sync.Pool{New: func() any {
	raw := make([]byte, directChunkSize+directBlockSize)
	offset := int(uintptr(unsafe.Pointer(&raw[0])) & (directBlockSize - 1))
	if offset != 0 {
		offset = directBlockSize - offset
	}
	return &alignedBuffer{bytes: raw[offset : offset+directChunkSize]}
}}
