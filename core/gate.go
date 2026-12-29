package main

import (
	"context"
	"net"
	"sync"
)

// 开关初始全关。每个请求从排队到双向转发结束都持有一条记录。
type link struct {
	group            byte
	client, upstream net.Conn
	cancel           context.CancelFunc
}
type gate struct {
	mu    sync.Mutex
	mask  byte
	links map[*link]bool
}

func newGate() *gate { return &gate{links: make(map[*link]bool)} }
func group(host string) byte {
	switch service(host) {
	case anthropic:
		return 1
	case google, openAI:
		return 2
	}
	return 0
}
func (g *gate) enabled(bit byte) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.mask&bit != 0
}

// 先在锁内撤销授权，再关闭连接，避免关闭一个慢连接时阻塞其他组。
func (g *gate) set(mask byte) {
	if mask > 3 {
		mask = 0
	}
	g.mu.Lock()
	g.mask = mask
	var closed []*link
	for l := range g.links {
		if mask&l.group == 0 {
			delete(g.links, l)
			closed = append(closed, l)
		}
	}
	g.mu.Unlock()
	for _, l := range closed {
		l.cancel()
		l.client.Close()
		if l.upstream != nil {
			l.upstream.Close()
		}
	}
}
func (g *gate) begin(host string, client net.Conn, cancel context.CancelFunc) *link {
	g.mu.Lock()
	defer g.mu.Unlock()
	bit := group(host)
	if g.mask&bit == 0 {
		return nil
	}
	l := &link{group: bit, client: client, cancel: cancel}
	g.links[l] = true
	return l
}
func (g *gate) finish(l *link) { g.mu.Lock(); delete(g.links, l); g.mu.Unlock() }
func (g *gate) attach(l *link, c net.Conn) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.links[l] || g.mask&l.group == 0 {
		return false
	}
	l.upstream = c
	return true
}
