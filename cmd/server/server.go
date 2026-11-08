package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"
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

// 연결당 TCP 수신 버퍼 상한입니다. 1MB면 RTT 10ms 기준 연결당 약 100MB/s를 받을 수 있습니다.
const connectionReceiveBuffer = 1 << 20

// # 연결별 TCP 수신 버퍼 제한 기능
//
// Linux는 수신 버퍼를 연결마다 tcp_rmem 최대값(Docker Desktop 기준 32MB)까지 자동으로 키웁니다.
// 영상 업로드처럼 디스크가 네트워크보다 느리면 받은 데이터가 소켓 버퍼에 쌓이고, 이 메모리도
// 컨테이너 메모리로 계산됩니다. 512MB 컨테이너에서 동시 업로드 32개일 때 소켓 버퍼만 470MB를
// 넘어 OOM이 발생했습니다. 상한을 두면 연결 수가 늘어도 소켓 메모리가 연결 수 × 수 MB로 제한되고,
// 보내는 쪽은 TCP 흐름 제어로 서버가 읽는 속도에 맞춰 기다립니다.
func limitReceiveBuffer(ctx context.Context, conn net.Conn) context.Context {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetReadBuffer(connectionReceiveBuffer)
	}
	return ctx
}

// # HTTP 서버 실행 및 종료 기능
func serve(server *http.Server, stop context.CancelFunc) {
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("server: %v", err)
		stop()
	}
}
