package media

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// 두 업로드 경로가 같은 볼륨의 여유 공간을 검사하므로 예약을 직렬화합니다.
const mediaReservationLock int64 = 0x5353564944454F

type diskCapacity struct {
	availableBytes, totalBytes uint64
	availableFiles, totalFiles uint64
	blockSize                  uint64
}

// 테스트에서 실제 디스크를 채우지 않고 여유 공간의 경계를 검증합니다.
var readDiskCapacity = diskSpace

// 호출자는 미디어 예약 잠금을 잡은 상태에서 검사와 새 예약을 수행합니다.
func requireMediaSpace(ctx context.Context, tx pgx.Tx, directory string, size int64) error {
	var pendingBytes, pendingFiles uint64
	err := tx.QueryRow(ctx, `SELECT COALESCE(sum(bytes), 0)::bigint,count(*) FROM (
		SELECT bytes FROM media_video_uploads WHERE NOT completed
		UNION ALL
		SELECT bytes FROM media_image_uploads WHERE reservation_expires_at IS NOT NULL
	) AS pending`).Scan(&pendingBytes, &pendingFiles)
	if err != nil {
		return err
	}
	space, err := readDiskCapacity(directory)
	if err != nil {
		return err
	}
	floor := min(space.totalBytes/minFreeVideoDiskDivisor, maxMinFreeVideoDiskBytes)
	if space.availableBytes < floor || space.availableBytes-floor < pendingBytes {
		return ErrVideoStorageFull
	}
	remaining := space.availableBytes - floor - pendingBytes
	// 실제 할당은 블록 단위이므로 예약 파일마다 반올림 공간도 남깁니다.
	if remaining < uint64(size) || pendingFiles+1 > (remaining-uint64(size))/max(1, space.blockSize) {
		return ErrVideoStorageFull
	}
	if space.totalFiles != 0 {
		fileFloor := max(1, min(space.totalFiles/minFreeVideoDiskDivisor, 1024))
		if space.availableFiles <= fileFloor || space.availableFiles-fileFloor <= pendingFiles {
			return ErrVideoStorageFull
		}
	}
	return nil
}
