package main

import (
	"context"
	"io"
	"net/netip"
	"os"
	"time"
)

// 在用户态隧道中向指定解析器发出查询，避免用系统 DNS 探测目标。
func checkPath(s *session) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t, err := s.start(ctx)
	if err != nil {
		return false
	}
	before := t.bind.rx.Load()
	answers, e := t.stack.LookupContextHost(ctx, "claude.ai")
	if e == nil {
		for _, a := range answers {
			if ip, err := netip.ParseAddr(a); err == nil && public(ip) {
				s.mu.Lock()
				current := s.live == t
				s.mu.Unlock()
				return current
			}
		}
	}
	if ctx.Err() != nil {
		s.discardIdle(t, before)
	}
	return false
}

// 私有管道传递三位开关和探测请求。父进程退出后立即终止转发。
func control(s *session, g *gate) {
	var b [1]byte
	busy := make(chan struct{}, 1)

	send := func(v byte) {
		if _, err := os.Stdout.Write([]byte{v}); err != nil {
			os.Exit(0)
		}
	}
	for {
		if _, e := io.ReadFull(os.Stdin, b[:]); e != nil {
			os.Exit(0)
		}
		if b[0] <= allGroups {
			g.set(b[0])

			send('A' + b[0])
			if b[0] == 0 {
				go func() {
					s.mu.Lock()
					defer s.mu.Unlock()
					if !g.enabled(allGroups) && s.live != nil {
						s.live.dev.Close()
						s.live = nil
					}
				}()
			}
			continue
		}
		if b[0] != '?' {
			os.Exit(0)
		}
		if !g.enabled(1) {
			send('0')
			continue
		}
		select {
		case busy <- struct{}{}:
			go func() {
				ok := checkPath(s)
				<-busy
				if ok && g.enabled(1) {
					send('1')
				} else {
					send('0')
				}
			}()
		default:
			send('0')
		}
	}
}
