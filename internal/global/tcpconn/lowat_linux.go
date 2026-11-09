package tcpconn

import (
	"net"

	"golang.org/x/sys/unix"
)

// SetReceiveLowWater는 SO_RCVLOWAT을 설정합니다. 소켓에 bytes 이상 쌓이기 전에는 읽기 대기 중인
// 고루틴을 깨우지 않으므로, 작은 패킷이 잇따라 올 때 깨어남·읽기 횟수가 줄어듭니다.
// 1이 기본값입니다. 지원하지 않는 환경에서는 아무것도 하지 않습니다.
func SetReceiveLowWater(conn *net.TCPConn, bytes int) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVLOWAT, bytes)
	})
}
