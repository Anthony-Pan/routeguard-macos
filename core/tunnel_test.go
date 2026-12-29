package main

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"golang.org/x/net/dns/dnsmessage"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func fakeConfig() string {
	return fmt.Sprintf("[Interface]\nAddress=10.77.0.4/32\nPrivateKey=%s\nDNS=10.77.0.5\n[Peer]\nPublicKey=%s\nEndpoint=example.flow.host:1234\nAllowedIPs=0.0.0.0/0,::/0\n", base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")), base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
}
func TestProfile(t *testing.T) {
	s := fakeConfig()
	if _, err := parse(s); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		s + "PostUp=bad", s + "[Peer]\n", strings.Replace(s, "example.flow.host", "127.0.0.1", 1), strings.Replace(s, "example.flow.host", "notflow.host", 1), strings.Replace(s, "0.0.0.0/0", "10.0.0.0/8", 1)} {
		if _, err := parse(bad); err == nil {
			t.Fatal("异常配置未被拒绝")
		}
	}
}
func TestDeny(t *testing.T) {
	for _, host := range []string{"example.org:443", "claude.ai.evil.invalid:443", "claude.ai:80", "@anthropic.com:443", "127.0.0.1:443", "notclaude.ai:443", "one..claude.ai:443"} {
		a, b := net.Pipe()
		go handle(a, func(ctx context.Context, host string) (net.Conn, error) {
			t.Error("不应发起请求")
			return nil, unready
		})
		fmt.Fprintf(b, "CONNECT %s HTTP/1.1\r\n\r\n", host)
		str, _ := bufio.NewReader(b).ReadString('\n')
		b.Close()
		if !strings.Contains(str, "403") {
			t.Error(host, str)
		}
	}
}
func localPort(t *testing.T) netip.AddrPort {
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	p := c.LocalAddr().(*net.UDPAddr).AddrPort()
	c.Close()
	return p
}
func TestScopedPhysical(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	nic, ip, e := getUplink(ctx)
	if e != nil {
		t.Skip("当前没有可用于检查绑定的物理接口")
	}
	b := &scoped{nic: nic, local: ip, server: netip.MustParseAddrPort("192.0.2.1:1111")}
	if _, _, e := b.Open(0); e != nil {
		t.Fatal(e)
	}
	b.Close()
	t.Log("已验证接口绑定", nic.Name, "没有发送数据包")
}
func TestTunnel(t *testing.T) {
	nic, e := net.InterfaceByName("lo0")
	if e != nil {
		t.Fatal(e)
	}
	loop := netip.MustParseAddr("127.0.0.1")
	private := func() *ecdh.PrivateKey {
		k, e := ecdh.X25519().GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		return k
	}
	a, b := private(), private()
	ip := netip.MustParseAddr("192.0.2.43")
	peer := localPort(t)
	bind := &scoped{nic: *nic, local: loop, server: peer}
	cfg := settings{private: hex.EncodeToString(a.Bytes()), public: hex.EncodeToString(b.PublicKey().Bytes()), address: netip.MustParseAddr("10.70.0.4"), resolver: ip, mtu: 1280}
	client, e := build(cfg, bind)
	if e != nil {
		t.Fatal(e)
	}
	defer client.dev.Close()
	clientPort := bind.sock.LocalAddr().(*net.UDPAddr).AddrPort()
	cfg.private, cfg.public, cfg.address = hex.EncodeToString(b.Bytes()), hex.EncodeToString(a.PublicKey().Bytes()), ip
	serverBind := &scoped{nic: *nic, local: loop, server: clientPort}
	server, e := buildOnPort(cfg, serverBind, peer.Port())
	if e != nil {
		t.Fatal(e)
	}
	defer server.dev.Close()
	dns, e := server.stack.ListenUDPAddrPort(netip.AddrPortFrom(ip, 53))
	if e != nil {
		t.Fatal(e)
	}
	defer dns.Close()
	serverSocket, e := server.stack.ListenTCPAddrPort(netip.AddrPortFrom(ip, 443))
	if e != nil {
		t.Fatal(e)
	}
	defer serverSocket.Close()
	query := make(chan string, 1)
	go func() {
		buf := make([]byte, 2048)
		n, from, e := dns.ReadFrom(buf)
		if e != nil {
			return
		}
		var q dnsmessage.Message
		if q.Unpack(buf[:n]) != nil || len(q.Questions) != 1 {
			return
		}
		query <- q.Questions[0].Name.String()
		q.Response = true
		q.RecursionAvailable = true
		q.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 15}, Body: &dnsmessage.AResource{A: ip.As4()}}}
		raw, _ := q.Pack()
		dns.WriteTo(raw, from)
	}()
	go func() {
		c, err := serverSocket.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		x, _ := bufio.NewReader(c).ReadString('\n')
		if x == "test-opaque\n" {
			fmt.Fprintln(c, "test-return")
		}
	}()
	x, y := net.Pipe()
	defer y.Close()
	go handle(x, client.open)
	y.SetDeadline(time.Now().Add(6 * time.Second))
	fmt.Fprint(y, "CONNECT cold.claude.ai:443 HTTP/1.1\r\n\r\n")
	rd := bufio.NewReader(y)
	status, _ := rd.ReadString('\n')
	if !strings.Contains(status, "200") {
		t.Fatal("冷启动失败", status)
	}
	rd.ReadString('\n')
	fmt.Fprintln(y, "test-opaque")
	reply, _ := rd.ReadString('\n')
	if reply != "test-return\n" {
		t.Fatal("字节转发失败")
	}
	if <-query != "cold.claude.ai." {
		t.Fatal("测试域名不匹配")
	}
	t.Log("回环测试已覆盖冷启动握手、隧道内解析、TCP 和双向转发")
}

func TestRetryDoesNotReplaceAnEstablishedOrNewerTunnel(t *testing.T) {
	a, b := &tunnel{bind: &scoped{}}, &tunnel{bind: &scoped{}}
	a.bind.tx.Add(1)
	b.bind.tx.Add(1)
	b.bind.rx.Add(1)
	s := &session{live: b}
	if s.discardIdle(a, 0) || s.discardIdle(b, 0) || s.live != b {
		t.Fatal("重试干扰了活动会话")
	}
}
