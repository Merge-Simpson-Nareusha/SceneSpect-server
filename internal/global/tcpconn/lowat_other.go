//go:build !linux

package tcpconn

import "net"

// SetReceiveLowWater는 Linux에서만 동작합니다(macOS의 SO_RCVLOWAT은 kqueue 깨움에 반영되지 않습니다).
func SetReceiveLowWater(*net.TCPConn, int) {}
