package main

import (
	"context"
	"errors"
	"log"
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
	}
}

// # HTTP 서버 실행 및 종료 기능
func serve(server *http.Server, stop context.CancelFunc) {
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("server: %v", err)
		stop()
	}
}
