package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/tcpconn"
)

// # HTTP 서버 구성 기능
func newHTTPServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		// 기본값 1MB 대신 64KB로 제한합니다. JWT·쿠키를 포함해도 수 KB 수준이라 여유가 충분하고,
		// 연결마다 헤더 파싱에 잡히는 메모리 상한을 줄입니다.
		MaxHeaderBytes: 64 << 10,
		ConnContext:    limitReceiveBuffer,
	}
}

// 연결당 TCP 수신 버퍼 상한입니다. 512KB면 RTT 10ms에서도 연결당 약 50MB/s를 받을 수 있습니다.
const connectionReceiveBuffer = 512 << 10

// # 연결별 TCP 수신 버퍼 제한 기능
//
// Linux는 수신 버퍼를 연결마다 tcp_rmem 최대값(Docker Desktop 기준 32MB)까지 자동으로 키웁니다.
// 영상 업로드처럼 디스크가 네트워크보다 느리면 받은 데이터가 소켓 버퍼에 쌓이고, 이 메모리도
// 컨테이너 메모리로 계산됩니다. 512MB 컨테이너에서 동시 업로드 32개일 때 소켓 버퍼만 470MB를
// 넘어 OOM이 발생했습니다. 상한을 두면 소켓 메모리가 연결당 최대 약 1MB(설정값의 2배, 커널 관리 비용 포함)로
// 묶이고, 넘치는 데이터는 TCP 흐름 제어로 클라이언트가 서버 속도에 맞춰 기다립니다.
// 버퍼가 작을수록 메모리는 적지만 더 자주 깨어나 읽어야 해서 CPU를 더 씁니다. SO_RCVLOWAT
// (handler/lowwater.go)으로 깨어나는 횟수를 줄인 상태에서 1MB와 512KB를 비교하면 1GiB당 CPU와 처리량은
// 측정 오차 안에서 같고, 동시 64개 업로드의 소켓 메모리는 125MB → 62MB로 절반이 되어 512KB로 둡니다.
func limitReceiveBuffer(ctx context.Context, conn net.Conn) context.Context {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetReadBuffer(connectionReceiveBuffer)
	}
	// 영상 업로드 핸들러가 SO_RCVLOWAT을 조정할 수 있도록 연결을 요청 컨텍스트에 담습니다.
	return tcpconn.WithConn(ctx, conn)
}

// # HTTP 서버 실행 및 종료 기능
func serve(server *http.Server, stop context.CancelFunc) {
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("server: %v", err)
		stop()
	}
}
