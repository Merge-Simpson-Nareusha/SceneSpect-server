package main

import (
	"log"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// cgroup v2와 v1에서 컨테이너 메모리 상한을 읽는 경로입니다.
var cgroupMemoryLimitFiles = []string{
	"/sys/fs/cgroup/memory.max",
	"/sys/fs/cgroup/memory/memory.limit_in_bytes",
}

// # 컨테이너 메모리 상한 기반 GC 목표 설정 기능
//
// Go 런타임은 GOMAXPROCS와 달리 컨테이너 메모리 상한을 자동으로 반영하지 않습니다.
// 기본 GOGC만으로는 힙이 살아있는 데이터의 약 2배까지 커질 수 있어, 큰 이미지를 디코딩하는 순간
// 컨테이너가 OOM으로 종료될 수 있습니다. 상한의 90%를 soft limit으로 지정하면 그 근처에서 GC가
// 더 자주 돌아 메모리를 회수합니다. GOMEMLIMIT이 직접 설정되어 있으면 그 값을 우선합니다.
func applyContainerMemoryLimit() {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	for _, path := range cgroupMemoryLimitFiles {
		limit, ok := readMemoryLimit(path)
		if !ok {
			continue
		}
		softLimit := limit / 10 * 9
		debug.SetMemoryLimit(softLimit)
		log.Printf("memory: container limit %d MiB, GOMEMLIMIT set to %d MiB", limit>>20, softLimit>>20)
		return
	}
}

func readMemoryLimit(path string) (int64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "max" {
		return 0, false
	}
	limit, err := strconv.ParseInt(value, 10, 64)
	// cgroup v1은 상한이 없을 때 매우 큰 값(페이지 정렬된 int64 최대값)을 돌려줍니다.
	if err != nil || limit <= 0 || limit >= 1<<50 {
		return 0, false
	}
	return limit, true
}
