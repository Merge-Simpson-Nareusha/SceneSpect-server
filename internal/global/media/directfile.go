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
	// directChunkSize는 정렬되지 않은 데이터를 모아 쓰는 임시 버퍼 크기입니다.
	directChunkSize = 512 << 10
)

// VideoWriteAlignment는 영상 저장에 넘기는 데이터의 주소와 길이를 맞추면 복사 없이 디스크로 바로
// 쓸 수 있는 단위입니다(O_DIRECT 블록 크기).
const VideoWriteAlignment = directBlockSize

// # 영상 페이지 캐시 우회 쓰기 기능 (O_DIRECT)
//
// 일반 쓰기는 데이터를 커널 페이지 캐시에 한 번 더 복사하고, 커널이 그 캐시를 관리·기록·회수합니다.
// 영상처럼 한 번 쓰고 바로 다시 읽지 않는 큰 파일에서는 이 작업이 CPU의 상당 부분을 차지하고,
// 캐시가 컨테이너 메모리로도 계산됩니다. O_DIRECT로 열면 사용자 버퍼에서 디스크로 바로 보내므로
// 페이지 캐시 복사·관리 비용과 메모리가 모두 사라집니다.
// 측정(512MB 컨테이너): 1GiB당 CPU 약 45% 감소, 동시 32개에서 파일 캐시 166MB → 9MB.
//
// 넘겨받은 데이터의 주소와 길이가 4KB 단위로 맞으면(영상 업로드 읽기 버퍼가 그렇게 넘깁니다)
// 그 버퍼에서 바로 씁니다. 맞지 않는 앞뒤 자투리만 공용 정렬 버퍼에 모아 쓰고, 다 쓰면 버퍼를
// 돌려주므로 업로드마다 버퍼를 계속 붙잡지 않습니다.
// O_DIRECT를 지원하지 않는 환경(macOS, tmpfs 등)에서는 writeBehindFile을 씁니다.
type directFile struct {
	file    *os.File
	buffer  *alignedBuffer // 자투리를 모으는 동안에만 빌립니다.
	used    int
	flushed int64
}

func (d *directFile) Write(p []byte) (int, error) {
	total := len(p)
	// 모아 둔 자투리가 블록 단위로 끝나 있으면 먼저 쓰고, 정렬된 입력은 복사 없이 씁니다.
	if direct := len(p) &^ (directBlockSize - 1); direct > 0 && isBlockAligned(p) && d.used%directBlockSize == 0 {
		if d.used > 0 {
			if err := d.writeBuffered(d.used); err != nil {
				return 0, err
			}
		}
		acquireVideoWrite()
		n, err := d.file.Write(p[:direct])
		releaseVideoWrite()
		d.flushed += int64(n)
		if err != nil {
			return n, err
		}
		p = p[direct:]
	}
	for len(p) > 0 {
		if d.buffer == nil {
			d.buffer = directBuffers.Get().(*alignedBuffer)
		}
		n := copy(d.buffer.bytes[d.used:], p)
		d.used += n
		p = p[n:]
		if d.used == directChunkSize {
			if err := d.writeBuffered(directChunkSize); err != nil {
				return total - len(p), err
			}
		}
	}
	return total, nil
}

// writeBuffered는 정렬 버퍼의 앞 size바이트를 쓰고, 버퍼를 비웠으면 공용 풀에 돌려줍니다.
func (d *directFile) writeBuffered(size int) error {
	acquireVideoWrite()
	_, err := d.file.Write(d.buffer.bytes[:size])
	releaseVideoWrite()
	d.flushed += int64(size)
	d.used = 0
	d.release()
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

func isBlockAligned(p []byte) bool {
	return uintptr(unsafe.Pointer(unsafe.SliceData(p)))&(directBlockSize-1) == 0
}

type alignedBuffer struct{ bytes []byte }

// directBuffers는 자투리용 정렬 버퍼를 업로드끼리 나눠 씁니다.
var directBuffers = sync.Pool{New: func() any {
	raw := make([]byte, directChunkSize+directBlockSize)
	offset := int(uintptr(unsafe.Pointer(&raw[0])) & (directBlockSize - 1))
	if offset != 0 {
		offset = directBlockSize - offset
	}
	return &alignedBuffer{bytes: raw[offset : offset+directChunkSize]}
}}
