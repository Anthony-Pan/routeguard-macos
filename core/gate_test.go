package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	previous := zoneMap
	zoneMap = withCustom([]string{"team.example.org"})
	t.Cleanup(func() { zoneMap = previous })
	g := newGate()
	limits := newLimits()
	limits.guard = g
	var count atomic.Int64
	mock := func(_ context.Context, host string) (net.Conn, error) {
		count.Add(1)
		a, b := net.Pipe()
		go func() { defer b.Close(); io.Copy(b, b) }()
		return a, nil
	}
	request := func(host string, ok bool) net.Conn {
		a, b := net.Pipe()
		b.SetDeadline(time.Now().Add(time.Second * 3))
		go handleLimited(a, mock, limits)
		fmt.Fprintf(b, "CONNECT %s:443 HTTP/1.1\r\n\r\n", host)
		r := bufio.NewReader(b)
		line, _ := r.ReadString('\n')
		if ok != strings.HasPrefix(line, "HTTP/1.1 200 ") || !ok && !strings.HasPrefix(line, "HTTP/1.1 503 ") {
			t.Fatalf("%s 的开关状态异常 %q", host, line)
		}
		if !ok {
			b.Close()
			return nil
		}
		r.ReadString('\n')
		return b
	}
	check := func(c net.Conn, active bool) {
		c.SetDeadline(time.Now().Add(time.Second))
		_, e := c.Write([]byte{'x'})
		var b [1]byte
		_, f := io.ReadFull(c, b[:])
		if (e == nil && f == nil && b[0] == 'x') != active {
			t.Fatal("已有连接未遵守开关状态")
		}
		if !active {
			c.Close()
		}
	}
	request("claude.ai", false)
	request("chatgpt.com", false)
	if count.Load() != 0 {
		t.Fatal("关闭后仍启动了隧道")
	}
	g.set(3)
	a, b, c := request("api.anthropic.com", true), request("chatgpt.com", true), request("gmail.com", true)
	check(a, true)
	check(b, true)
	check(c, true)
	g.set(2)
	check(a, false)
	check(b, true)
	check(c, true)
	request("claude.ai", false)
	g.set(1)
	check(b, false)
	check(c, false)
	request("www.google.com", false)
	request("api.openai.com", false)
	a = request("claude.ai", true)
	g.set(0)
	check(a, false)
	for _, n := range []string{"claude.ai", "chatgpt.com", "www.google.com"} {
		request(n, false)
	}
	g.set(3)
	b = request("chatgpt.com", true)
	check(b, true)
	g.set(0)
	check(b, false)
	g.set(allGroups)
	a, b, c = request("api.team.example.org", true), request("openai.com", true), request("claude.ai", true)
	g.set(3)
	check(a, false)
	request("team.example.org", false)
	check(b, true)
	check(c, true)
	g.set(4)
	check(b, false)
	check(c, false)
	a = request("team.example.org", true)
	check(a, true)
	g.set(8)
	check(a, false)
	request("team.example.org", false)
	t.Log("验证默认阻断、独立自定义分组、结束旧连接、总开关和恢复")
}
func TestDisableWhileConnecting(t *testing.T) {
	g := newGate()
	g.set(3)
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	ctx, cancel := context.WithCancel(context.Background())
	l := g.begin("claude.ai", a, cancel)
	g.set(2)
	g.set(3)
	if ctx.Err() == nil || g.attach(l, a) {
		t.Fatal("旧连接越过了开关")
	}
}
