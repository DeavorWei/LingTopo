package main

import (
	"fmt"
	"net"

	"lingtopo/internal/config"
	"lingtopo/internal/logger"
)

type tcpListenFunc func(network, address string) (net.Listener, error)

// listenWithPortFallback binds host:port and shifts the port by +1 on each bind
// failure. At most config.MaxPortConflicts failures are tolerated; the next one
// aborts startup. Port 0 keeps the standard "let the OS pick a free port" behaviour.
func listenWithPortFallback(host string, port int, listen tcpListenFunc) (net.Listener, error) {
	if port < 0 || port > 65535 {
		return nil, fmt.Errorf("无效的监听端口 %d", port)
	}

	attempts := config.MaxPortConflicts + 1
	if port == 0 {
		attempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		candidate := port + attempt
		if candidate > 65535 {
			return nil, fmt.Errorf("监听端口 %d 超出有效范围", candidate)
		}

		addr := net.JoinHostPort(host, fmt.Sprint(candidate))
		ln, err := listen("tcp", addr)
		if err == nil {
			if attempt > 0 {
				logger.Warn("main", "端口 %d 不可用，改用端口 %d（已冲突 %d 次）", port, candidate, attempt)
			}
			return ln, nil
		}

		lastErr = err
		if attempt < attempts-1 {
			logger.Warn("main", "监听 %s 失败: %v，尝试下一个端口 %d (%d/%d)", addr, err, candidate+1, attempt+1, config.MaxPortConflicts)
		}
	}

	if port == 0 {
		return nil, fmt.Errorf("无法监听随机端口: %w", lastErr)
	}
	return nil, fmt.Errorf("无法启动服务：端口 %d~%d 连续 %d 次监听失败（最多允许 %d 次冲突）: %w",
		port, port+attempts-1, attempts, config.MaxPortConflicts, lastErr)
}
