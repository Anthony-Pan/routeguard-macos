package main

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestProfileOutage(t *testing.T) {
	r := unified("testdata/absent.conf")
	if checkPath(r.only) {
		t.Fatal("缺少配置时不应通过检查")
	}
	for _, name := range []string{"claude.ai", "api.anthropic.com", "console.anthropic.com", "chatgpt.com", "www.google.com"} {
		a, b := net.Pipe()
		go handle(a, r.dial)
		b.SetDeadline(time.Now().Add(time.Second))
		fmt.Fprintf(b, "CONNECT %s:443 HTTP/1.1\r\n\r\n", name)
		line, _ := bufio.NewReader(b).ReadString('\n')
		b.Close()
		if !strings.HasPrefix(line, "HTTP/1.1 503 ") {
			t.Fatal("本应阻断", name, line)
		}
	}
	t.Log("缺少配置时所有本机 CONNECT 请求均被拒绝")
}
