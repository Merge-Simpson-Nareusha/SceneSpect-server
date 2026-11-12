package handler

import (
	"io"
	"net"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/tcpconn"
)

const (
	// receiveLowWater만큼 소켓에 쌓였을 때 읽습니다. 수신 버퍼(512KB, cmd/server/server.go)의 1/4로,
	// 기다리는 동안에도 보내는 쪽 창이 충분히 남아 처리량이 줄지 않습니다.
	receiveLowWater = 128 << 10
	// net/http 내부 버퍼(4KB)가 미리 읽었을 수 있는 양보다 넉넉히 남겨, 기준을 원래대로 돌리는
	// 시점이 실제 소켓에 남은 양보다 늦지 않게 합니다.
	lowWaterMargin = 64 << 10
)

// # 영상 본문 묶음 수신 기능
//
// 네트워크 경로에 따라(예: Docker Desktop 포트 전달) 데이터가 수 KB 조각으로 도착하면, 서버는 조각마다
// 깨어나 몇 KB씩 읽게 됩니다. 이때 CPU 대부분이 읽기 시스템 콜과 Go 스케줄러의 스레드 깨우기(futex)에
// 쓰였습니다. 본문이 충분히 남아 있는 동안 SO_RCVLOWAT을 128KB로 두면 그만큼 쌓였을 때만 깨어납니다.
// 측정(Docker Desktop 포트 전달, 평균 조각 5KB): 1GiB당 CPU 4.8초 → 약 1초, 처리량 변화 없음.
//
// 남은 본문이 기준보다 적은데 기준을 그대로 두면 끝부분을 영영 읽지 못할 수 있으므로, Content-Length로
// 남은 양을 계산해 끝에 가까워지면 기준을 1(기본값)로 되돌립니다. 소켓 버퍼가 가득 차거나 연결이
// 닫히면 커널이 기준과 상관없이 깨우므로 멈추지 않습니다. 연결은 다음 요청에 재사용될 수 있어
// 처리 후에는 반드시 기본값으로 복구합니다.
type lowWaterReader struct {
	reader    io.Reader
	conn      *net.TCPConn
	remaining int64
	current   int
}

// newLowWaterReader는 Content-Length를 알고 TCP 연결을 꺼낼 수 있을 때만 묶음 수신을 켭니다.
func newLowWaterReader(reader io.Reader, conn *net.TCPConn, contentLength int64) *lowWaterReader {
	if conn == nil || contentLength <= receiveLowWater+lowWaterMargin {
		return nil
	}
	return &lowWaterReader{reader: reader, conn: conn, remaining: contentLength, current: 1}
}

func (r *lowWaterReader) Read(p []byte) (int, error) {
	want := 1
	if r.remaining > receiveLowWater+lowWaterMargin {
		want = receiveLowWater
	}
	if want != r.current {
		tcpconn.SetReceiveLowWater(r.conn, want)
		r.current = want
	}
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	return n, err
}

// reset은 연결을 기본 상태로 되돌립니다.
func (r *lowWaterReader) reset() {
	if r.current != 1 {
		tcpconn.SetReceiveLowWater(r.conn, 1)
		r.current = 1
	}
}
