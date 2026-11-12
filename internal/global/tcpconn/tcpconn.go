// Package tcpconn은 HTTP 요청 처리 중에 그 요청이 들어온 TCP 연결을 꺼내 소켓 옵션을 조정하게 합니다.
package tcpconn

import (
	"context"
	"net"
)

type contextKey struct{}

// WithConn은 http.Server.ConnContext에서 호출해 연결을 컨텍스트에 담습니다.
func WithConn(ctx context.Context, conn net.Conn) context.Context {
	if tcp, ok := conn.(*net.TCPConn); ok {
		return context.WithValue(ctx, contextKey{}, tcp)
	}
	return ctx
}

// FromContext는 요청 컨텍스트에 담긴 TCP 연결을 돌려줍니다. 없으면 nil입니다.
func FromContext(ctx context.Context) *net.TCPConn {
	tcp, _ := ctx.Value(contextKey{}).(*net.TCPConn)
	return tcp
}
