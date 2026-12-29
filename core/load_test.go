package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBurst(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var held []net.Conn
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()

	mock := func(_ context.Context, host string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() { defer b.Close(); io.Copy(b, b) }()
		return a, nil
	}
	go serveWithDial(l, mock)
	open := func(host string) net.Conn {
		c, err := net.DialTimeout("tcp4", l.Addr().String(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		c.SetDeadline(time.Now().Add(5 * time.Second))
		_, err = fmt.Fprintf(c, "CONNECT %s:443 HTTP/1.1\r\nHost: %s:443\r\n\r\n", host, host)
		if err != nil {
			t.Fatalf("连接 %d 写入 %s 失败，%v", len(held), host, err)
		}
		r := bufio.NewReader(c)
		line, err := r.ReadString('\n')
		if err != nil || !strings.Contains(line, " 200 ") {
			t.Fatalf("连接 %d %s 状态=%q 错误=%v", len(held), host, line, err)
		}
		if z, _ := r.ReadString('\n'); z != "\r\n" {
			t.Fatal("响应头异常")
		}
		return c
	}
	for i := 0; i < 64; i++ {
		open([]string{"chatgpt.com", "www.google.com"}[i%2])
	}
	probe := open("claude.ai")
	for i := 0; i < 126; i++ {
		open([]string{"api.anthropic.com", "api.openai.com", "accounts.google.com"}[i%3])
	}
	open("claude.ai")
	for _, c := range []net.Conn{probe, held[0], held[len(held)-1]} {
		if _, err := c.Write([]byte("check")); err != nil {
			t.Fatal(err)
		}
		var b [5]byte
		if _, err := io.ReadFull(c, b[:]); err != nil || string(b[:]) != "check" {
			t.Fatal(err)
		}
	}
	t.Log("本机模拟 192 个并发连接，Claude 和旧连接仍然可用")
}

func TestFairness(t *testing.T) {
	l := newLimits()
	if l.forHost("claude.ai") != l.claude || l.forHost("api.anthropic.com") != l.claude || l.forHost("api.openai.com") != l.openai || l.forHost("mail.google.com") != l.google || l.forHost("chatgpt.com") != l.openai {
		t.Fatal("容量隔离失败")
	}
	for i := 0; i < activeLimit; i++ {
		if !l.google.acquire() {
			t.Fatal(i)
		}
	}
	for i := 0; i < activeLimit; i++ {
		if !l.openai.acquire() {
			t.Fatal(i)
		}
	}
	if !l.claude.acquire() {
		t.Fatal("其他分组占用了 Claude 的配额")
	}
	l.claude.release()
	a, b := net.Pipe()
	defer b.Close()
	b.SetDeadline(time.Now().Add(4 * time.Second))
	go handleLimited(a, func(context.Context, string) (net.Conn, error) { t.Error("出现意外连接"); return nil, unready }, l)
	fmt.Fprint(b, "CONNECT www.google.com:443 HTTP/1.1\r\n\r\n")
	r, e := bufio.NewReader(b).ReadString('\n')
	if e != nil || !strings.Contains(r, " 503 ") {
		t.Fatal("应明确返回过载响应", e, r)
	}
	if len(l.google.waiting) != 0 {
		t.Fatal("队列项未释放")
	}
	go func() { time.Sleep(30 * time.Millisecond); l.google.release() }()
	if !l.google.acquire() {
		t.Fatal("空闲名额没有复用")
	}
	t.Log("其他分组占用 256 个名额时 Claude 仍可用，过载返回 503，释放后能恢复")
}
