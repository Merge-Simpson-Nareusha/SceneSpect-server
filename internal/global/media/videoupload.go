package media

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// # 영상 분할 업로드(조각 전송·제자리 재조립) 기능
//
// 큰 영상을 요청 하나로 보내면 연결이 한 번 멈추거나 끊기는 순간 처음부터 다시 보내야 합니다.
// macOS Docker Desktop 포트 전달에서는 동시 업로드 64개 중 1~4개가 몇 분씩 멈췄고, 이 몇 개가
// 전체 p95를 수백 초로 끌어올렸습니다. 분할 업로드는 영상을 조각(기본 8MB)으로 나눠 조각마다 따로
// 요청합니다. 조각 하나가 멈추면 클라이언트는 그 조각만 새 연결로 다시 보내면 되고(잃는 양은 최대
// 조각 하나), 한 영상의 조각 여러 개를 동시에 보내 연결 하나의 속도 한계(수신 창 ÷ RTT)도 넘을 수 있습니다.
//
// 재조립 단계는 따로 없습니다. 시작할 때 임시 파일을 하나 만들고, 조각을 받는 대로 최종 위치
// (조각 번호 × 조각 크기)에 바로 씁니다(pwrite). 조각을 각각 파일로 받았다가 합치면 디스크에 두 번
// 쓰지만, 이 방식은 한 번만 쓰고 완료 때는 이름만 바꿉니다. 조각 위치와 크기가 4KB 배수라 O_DIRECT로
// 읽기 버퍼에서 바로 디스크로 쓰며, multipart 경계 검색도 없어 단일 요청 업로드보다 CPU를 덜 씁니다.
//
// 진행 상태는 이 서버 프로세스 메모리에 있습니다. 서버를 여러 대 띄우면 같은 업로드의 요청이 같은
// 서버로 가야 하고(sticky), 서버가 재시작되면 진행 중인 업로드는 처음부터 다시 시작해야 합니다.
var (
	ErrVideoUploadNotFound   = errors.New("video upload not found")
	ErrVideoUploadIncomplete = errors.New("video upload has missing chunks")
	ErrInvalidVideoChunk     = errors.New("invalid video chunk")
	ErrTooManyVideoUploads   = errors.New("too many active video uploads")
	// ErrVideoChunkSuperseded는 같은 조각을 다시 보내는 요청이 와서 이전 요청이 중단됐다는 뜻입니다.
	ErrVideoChunkSuperseded = errors.New("video chunk upload superseded by a newer attempt")
)

const (
	// DefaultVideoChunkBytes는 조각 크기입니다. 멈춘 조각을 다시 보낼 때 잃는 양(8MB)과 조각마다 드는
	// 요청·인증 비용(256MB 영상이면 32번) 사이에서 정했습니다. O_DIRECT 정렬을 위해 4KB의 배수여야 합니다.
	DefaultVideoChunkBytes = 8 << 20
	// videoUploadIdleTTL 동안 조각이 하나도 오지 않은 업로드는 버리고 임시 파일을 지웁니다.
	videoUploadIdleTTL     = time.Hour
	videoUploadSweepPeriod = 5 * time.Minute
	// 사용자 한 명과 서버 전체가 동시에 열어 둘 수 있는 업로드 수입니다. 임시 파일은 쓴 만큼만 디스크를
	// 차지하지만, 버려진 업로드가 TTL 동안 디스크를 붙잡지 않도록 상한을 둡니다.
	maxVideoUploadsPerOwner = 64
	maxVideoUploadsTotal    = 1024
	maxVideoFileNameBytes   = 255
	videoUploadFilePrefix   = ".upload-"
	mp4HeaderBytes          = 12
)

// VideoUploads는 진행 중인 분할 업로드를 관리합니다.
type VideoUploads struct {
	store     *Store
	chunkSize int64
	idleTTL   time.Duration

	mutex   sync.Mutex
	uploads map[string]*videoUpload
	owners  map[string]int
	sweeper *time.Timer
}

// VideoUploadStatus는 업로드 진행 상태입니다. MissingChunks는 아직 받지 못한 조각 번호(0부터)입니다.
type VideoUploadStatus struct {
	ID            string
	FileName      string
	Size          int64
	ChunkSize     int64
	ChunkCount    int
	MissingChunks []int
	ExpiresAt     time.Time
}

// SavedVideo는 저장이 끝난 영상입니다.
type SavedVideo struct {
	URL      string
	FileName string
	Size     int64
}

type videoUpload struct {
	id, owner, fileName string
	size, chunkSize     int64
	path                string
	file                *os.File
	direct              bool
	lastActive          atomic.Int64 // UnixNano

	// lock은 쓰기(RLock, 여러 조각이 동시에)와 완료·취소(Lock)를 나눕니다. 완료·취소는 진행 중인 디스크
	// 쓰기가 끝나기를 기다린 뒤 closed를 켜므로, 그 뒤에는 늦게 도착한 요청이 파일에 쓰지 못합니다.
	// 네트워크에서 읽는 동안에는 잠그지 않으므로 멈춘 요청이 완료를 막지 않습니다.
	lock   sync.RWMutex
	closed bool
	header [mp4HeaderBytes]byte
	chunks []videoChunk
}

type videoChunk struct {
	// mutex는 같은 조각을 다시 보내는 요청과 이전 요청의 쓰기 순서를 정합니다.
	mutex      sync.Mutex
	generation uint64
	received   bool
}

// NewVideoUploads는 store에 영상을 저장하는 분할 업로드 관리자를 만듭니다. chunkSize는 4KB의 배수여야 합니다.
// 서버가 비정상 종료되어 남은 오래된 임시 파일도 지웁니다.
func NewVideoUploads(store *Store, chunkSize int64) (*VideoUploads, error) {
	if chunkSize <= 0 || chunkSize%directBlockSize != 0 {
		return nil, errors.New("video chunk size must be a positive multiple of 4KB")
	}
	uploads := &VideoUploads{
		store:     store,
		chunkSize: chunkSize,
		idleTTL:   videoUploadIdleTTL,
		uploads:   make(map[string]*videoUpload),
		owners:    make(map[string]int),
	}
	uploads.removeStaleFiles(time.Now())
	return uploads, nil
}

func (u *VideoUploads) ChunkSize() int64 { return u.chunkSize }

// Start는 size바이트 영상의 업로드를 시작합니다.
func (u *VideoUploads) Start(owner, fileName string, size int64) (VideoUploadStatus, error) {
	fileName = filepath.Base(fileName)
	switch {
	case size > u.store.maxVideoBytes:
		return VideoUploadStatus{}, ErrVideoTooLarge
	case size < mp4HeaderBytes, fileName == "." || fileName == "/" || len(fileName) > maxVideoFileNameBytes:
		return VideoUploadStatus{}, ErrInvalidVideo
	}
	u.mutex.Lock()
	if u.owners[owner] >= maxVideoUploadsPerOwner || len(u.uploads) >= maxVideoUploadsTotal {
		u.mutex.Unlock()
		return VideoUploadStatus{}, ErrTooManyVideoUploads
	}
	// 파일을 여는 동안 다른 업로드 시작을 막지 않도록 자리만 먼저 잡습니다.
	u.owners[owner]++
	u.mutex.Unlock()

	id := uuid.NewString()
	path := filepath.Join(u.store.directory, videoUploadFilePrefix+id+".tmp")
	file, direct, err := openVideoFile(path)
	if err != nil {
		u.mutex.Lock()
		u.releaseOwnerLocked(owner)
		u.mutex.Unlock()
		return VideoUploadStatus{}, err
	}
	upload := &videoUpload{
		id: id, owner: owner, fileName: fileName,
		size: size, chunkSize: u.chunkSize,
		path: path, file: file, direct: direct,
		chunks: make([]videoChunk, (size+u.chunkSize-1)/u.chunkSize),
	}
	upload.touch()
	u.mutex.Lock()
	u.uploads[id] = upload
	if u.sweeper == nil {
		u.sweeper = time.AfterFunc(videoUploadSweepPeriod, u.sweep)
	}
	u.mutex.Unlock()
	return u.status(upload), nil
}

// Status는 받지 못한 조각 목록을 돌려줍니다. 끊긴 업로드를 이어 보낼 때 씁니다.
func (u *VideoUploads) Status(owner, id string) (VideoUploadStatus, error) {
	upload, err := u.lookup(owner, id)
	if err != nil {
		return VideoUploadStatus{}, err
	}
	return u.status(upload), nil
}

func (u *VideoUploads) status(upload *videoUpload) VideoUploadStatus {
	missing := []int{}
	for i := range upload.chunks {
		chunk := &upload.chunks[i]
		chunk.mutex.Lock()
		if !chunk.received {
			missing = append(missing, i)
		}
		chunk.mutex.Unlock()
	}
	return VideoUploadStatus{
		ID: upload.id, FileName: upload.fileName, Size: upload.size,
		ChunkSize: upload.chunkSize, ChunkCount: len(upload.chunks), MissingChunks: missing,
		ExpiresAt: time.Unix(0, upload.lastActive.Load()).Add(u.idleTTL),
	}
}

// WriteChunk는 body에서 index번 조각(정확히 length바이트)을 읽어 파일의 제 위치에 씁니다.
// 같은 조각을 다시 보내면 덮어쓰며, 이전 요청이 아직 진행 중이면 그 요청은 더 쓰지 못하고 중단됩니다.
func (u *VideoUploads) WriteChunk(owner, id string, index int, body io.Reader, length int64) error {
	upload, err := u.lookup(owner, id)
	if err != nil {
		return err
	}
	offset, expected, ok := upload.chunkRange(index)
	if !ok || length != expected {
		return ErrInvalidVideoChunk
	}
	generation := upload.claim(index)
	// 정렬된 512KB 버퍼로 소켓에서 바로 읽고, 그 버퍼에서 바로 디스크에 씁니다(사용자 공간 복사 없음).
	buffer := directBuffers.Get().(*alignedBuffer)
	defer directBuffers.Put(buffer)
	for written := int64(0); written < expected; {
		piece := buffer.bytes[:min(int64(len(buffer.bytes)), expected-written)]
		if _, err := io.ReadFull(body, piece); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		if u.store.videoRate != nil {
			u.store.videoRate.wait(len(piece))
		}
		if err := upload.writeAt(index, generation, piece, offset+written); err != nil {
			return err
		}
		written += int64(len(piece))
	}
	return upload.markReceived(index, generation)
}

// Complete는 모든 조각을 받았는지 확인하고 영상 파일로 확정합니다. 받지 못한 조각이 있으면
// ErrVideoUploadIncomplete를 돌려주고 업로드는 그대로 남으므로, 빠진 조각을 보낸 뒤 다시 부르면 됩니다.
func (u *VideoUploads) Complete(owner, id string) (SavedVideo, error) {
	upload, err := u.lookup(owner, id)
	if err != nil {
		return SavedVideo{}, err
	}
	upload.lock.Lock()
	if upload.closed {
		upload.lock.Unlock()
		return SavedVideo{}, ErrVideoUploadNotFound
	}
	for i := range upload.chunks {
		// Lock 중에는 쓰기 요청이 조각 상태를 바꿀 수 없지만, 다시 보내기 시작(claim)은 Lock 밖에서도
		// 일어나므로 조각 mutex로 읽습니다.
		chunk := &upload.chunks[i]
		chunk.mutex.Lock()
		received := chunk.received
		chunk.mutex.Unlock()
		if !received {
			upload.lock.Unlock()
			return SavedVideo{}, ErrVideoUploadIncomplete
		}
	}
	upload.closed = true
	header := upload.header
	upload.lock.Unlock()
	u.forget(upload)

	defer os.Remove(upload.path) // 이름을 바꾸고 나면 지울 파일이 없어 아무 일도 하지 않습니다.
	var finishErr error
	if upload.direct {
		// 마지막 조각은 4KB로 0을 채워 썼으므로 실제 길이로 자릅니다.
		finishErr = upload.file.Truncate(upload.size)
	}
	if closeErr := upload.file.Close(); finishErr == nil {
		finishErr = closeErr
	}
	if finishErr != nil {
		return SavedVideo{}, finishErr
	}
	if string(header[4:8]) != "ftyp" {
		return SavedVideo{}, ErrInvalidVideo
	}
	filename := uuid.NewString() + ".mp4"
	if err := os.Rename(upload.path, filepath.Join(u.store.directory, filename)); err != nil {
		return SavedVideo{}, err
	}
	return SavedVideo{URL: "/media/" + filename, FileName: upload.fileName, Size: upload.size}, nil
}

// Abort는 업로드를 취소하고 임시 파일을 지웁니다.
func (u *VideoUploads) Abort(owner, id string) error {
	upload, err := u.lookup(owner, id)
	if err != nil {
		return err
	}
	if !upload.discard() {
		return ErrVideoUploadNotFound
	}
	u.forget(upload)
	return nil
}

func (u *VideoUploads) lookup(owner, id string) (*videoUpload, error) {
	u.mutex.Lock()
	upload := u.uploads[id]
	u.mutex.Unlock()
	// 다른 사용자의 업로드는 존재 여부도 드러내지 않습니다.
	if upload == nil || upload.owner != owner {
		return nil, ErrVideoUploadNotFound
	}
	return upload, nil
}

func (u *VideoUploads) forget(upload *videoUpload) {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	if u.uploads[upload.id] == upload {
		delete(u.uploads, upload.id)
		u.releaseOwnerLocked(upload.owner)
	}
}

func (u *VideoUploads) releaseOwnerLocked(owner string) {
	if u.owners[owner] <= 1 {
		delete(u.owners, owner)
		return
	}
	u.owners[owner]--
}

// sweep은 오래 멈춘 업로드를 버립니다. 진행 중인 업로드가 있는 동안에만 타이머가 돕니다.
func (u *VideoUploads) sweep() {
	u.removeIdle(time.Now())
	u.mutex.Lock()
	u.sweeper = nil
	if len(u.uploads) > 0 {
		u.sweeper = time.AfterFunc(videoUploadSweepPeriod, u.sweep)
	}
	u.mutex.Unlock()
}

func (u *VideoUploads) removeIdle(now time.Time) {
	deadline := now.Add(-u.idleTTL).UnixNano()
	var idle []*videoUpload
	u.mutex.Lock()
	for _, upload := range u.uploads {
		if upload.lastActive.Load() < deadline {
			idle = append(idle, upload)
		}
	}
	u.mutex.Unlock()
	for _, upload := range idle {
		if upload.discard() {
			u.forget(upload)
		}
	}
}

// removeStaleFiles는 이전 실행에서 남은 임시 파일 중 TTL보다 오래된 것을 지웁니다. 진행 상태가 메모리에만
// 있어 재시작 후에는 이어 받을 수 없습니다. 같은 디렉터리를 쓰는 다른 서버의 진행 중인 파일은 건드리지 않도록
// 최근에 쓴 파일은 남깁니다.
func (u *VideoUploads) removeStaleFiles(now time.Time) {
	entries, err := os.ReadDir(u.store.directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), videoUploadFilePrefix) || !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) > u.idleTTL {
			_ = os.Remove(filepath.Join(u.store.directory, entry.Name()))
		}
	}
}

func (v *videoUpload) touch() { v.lastActive.Store(time.Now().UnixNano()) }

func (v *videoUpload) chunkRange(index int) (offset, length int64, ok bool) {
	if index < 0 || index >= len(v.chunks) {
		return 0, 0, false
	}
	offset = int64(index) * v.chunkSize
	return offset, min(v.chunkSize, v.size-offset), true
}

// claim은 index번 조각을 새로 받기 시작합니다. 이전 시도는 다음 쓰기에서 중단되고, 이 시도가 끝까지
// 받아야 조각을 받은 것으로 칩니다.
func (v *videoUpload) claim(index int) uint64 {
	v.touch()
	chunk := &v.chunks[index]
	chunk.mutex.Lock()
	defer chunk.mutex.Unlock()
	chunk.generation++
	chunk.received = false
	return chunk.generation
}

func (v *videoUpload) writeAt(index int, generation uint64, data []byte, offset int64) error {
	v.lock.RLock()
	defer v.lock.RUnlock()
	chunk := &v.chunks[index]
	chunk.mutex.Lock()
	defer chunk.mutex.Unlock()
	if v.closed {
		return ErrVideoUploadNotFound
	}
	if chunk.generation != generation {
		return ErrVideoChunkSuperseded
	}
	if offset == 0 {
		// 완료 때 파일을 다시 읽지 않고 MP4 형식(ftyp)을 확인하도록 앞부분을 기억합니다.
		copy(v.header[:], data)
	}
	if v.direct && len(data)%directBlockSize != 0 {
		// 영상 끝 조각입니다. 정렬 버퍼 안에서 4KB까지 0을 채워 쓰고, 완료 때 실제 길이로 자릅니다.
		length := len(data)
		data = data[:(length+directBlockSize-1)&^(directBlockSize-1)]
		clear(data[length:])
	}
	_, err := v.file.WriteAt(data, offset)
	v.touch()
	return err
}

func (v *videoUpload) markReceived(index int, generation uint64) error {
	v.lock.RLock()
	defer v.lock.RUnlock()
	chunk := &v.chunks[index]
	chunk.mutex.Lock()
	defer chunk.mutex.Unlock()
	if v.closed {
		return ErrVideoUploadNotFound
	}
	if chunk.generation != generation {
		return ErrVideoChunkSuperseded
	}
	chunk.received = true
	return nil
}

// discard는 진행 중인 디스크 쓰기가 끝나기를 기다렸다가 파일을 닫고 지웁니다. 이미 끝난 업로드면 false입니다.
func (v *videoUpload) discard() bool {
	v.lock.Lock()
	defer v.lock.Unlock()
	if v.closed {
		return false
	}
	v.closed = true
	_ = v.file.Close()
	_ = os.Remove(v.path)
	return true
}
