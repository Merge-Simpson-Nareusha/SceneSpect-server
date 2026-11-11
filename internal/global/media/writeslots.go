package media

// # 영상 디스크 쓰기 동시 수 상한 기능
//
// 디스크 쓰기 시스템 콜(O_DIRECT pwrite, 페이지 캐시 기록 대기)은 끝날 때까지 OS 스레드 하나를 붙잡습니다.
// Go는 다른 고루틴을 계속 돌리려고 스레드를 새로 만들므로, 동시에 진행 중인 쓰기 수만큼 스레드가 늘어납니다.
// 측정(홈서버, PID 128 컨테이너): 분할 업로드 64개를 조각 1개씩 보내면 스레드가 70~72개였고, 조각 2개씩
// (동시 쓰기 128개) 보내면 6초 만에 스레드를 더 만들지 못해(fork rejected by pids controller) 프로세스가
// 종료됐습니다. 그때 디스크는 아직 여유가 있었습니다.
//
// 영상 쓰기는 모두 슬롯 하나를 잡은 동안에만 합니다. 슬롯을 기다리는 쪽은 스레드 없이 고루틴으로만 대기하므로,
// 스레드 수가 업로드 수와 상관없이 일정합니다. 기다리는 동안 그 요청은 소켓을 읽지 않으므로, TCP가 보내는 쪽
// 속도를 디스크 속도에 맞춰 줄입니다.
// 측정(같은 조건, 슬롯 16개):
//   - 업로드 64개를 조각 2개씩 보내도 64개 모두 성공했고, 스레드는 24~26개였습니다.
//   - SSD 캐시가 끝난 뒤 쓰기 속도는 그대로(206~257 MiB/s)였고, 쓰기 대기는 131~155ms → 약 35ms로 줄었습니다.
//   - 동시 쓰기 요청이 32개인 조건(업로드 4개 × 조각 8개)에서 처리량은 1,243~1,335 → 1,287~1,288 MiB/s로
//     측정 오차 안이었습니다.
const maxConcurrentVideoWrites = 16

var videoWriteSlots = make(chan struct{}, maxConcurrentVideoWrites)

// acquireVideoWrite는 영상 디스크 쓰기 슬롯 하나를 잡습니다. 쓰기가 끝나면 releaseVideoWrite로 돌려줍니다.
func acquireVideoWrite() { videoWriteSlots <- struct{}{} }

func releaseVideoWrite() { <-videoWriteSlots }
