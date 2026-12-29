package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type family uint8

const (
	unknown family = iota
	anthropic
	openAI
	google
)

// 浏览器规则由同一份清单校验。新增域名时同步修改 browser 下的文件。
var zoneMap = map[string]family{
	"claude.ai":             anthropic,
	"claude.com":            anthropic,
	"anthropic.com":         anthropic,
	"claudeusercontent.com": anthropic,
	"claudemcpcontent.com":  anthropic,
	"claude.site":           anthropic,
	"openai.com":            openAI,
	"chatgpt.com":           openAI,
	"oaistatic.com":         openAI,
	"oaiusercontent.com":    openAI,
	"chat.com":              openAI,
	"oaistatsig.com":        openAI,
	"cdn.openaimerge.com":   openAI,
	"google.com":            google,
	"google.com.hk":         google,
	"google.cn":             google,
	"g.cn":                  google,
	"google.com.tw":         google,
	"google.co.jp":          google,
	"google.co.uk":          google,
	"google.com.sg":         google,
	"googleapis.com":        google,
	"googleusercontent.com": google,
	"gstatic.com":           google,
	"gstatic.cn":            google,
	"googleapis.cn":         google,
	"googlevideo.com":       google,
	"googlehosted.com":      google,
	"g.co":                  google,
	"goo.gl":                google,
	"gmail.com":             google,
	"googlemail.com":        google,
	"youtube.com":           google,
	"youtube-nocookie.com":  google,
	"youtu.be":              google,
	"ytimg.com":             google,
	"ggpht.com":             google,
	"ai.google":             google,
	"gemini.google":         google,
}

func service(host string) family {
	for {
		if k, ok := zoneMap[host]; ok {
			return k
		}
		i := strings.IndexByte(host, '.')
		if i < 0 {
			return unknown
		}
		host = host[i+1:]
	}
}

var validLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func allowed(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	for _, l := range strings.Split(s, ".") {
		if !validLabel.MatchString(l) {
			return false
		}
	}
	return service(s) != unknown
}

var validDevice = regexp.MustCompile("^en[0-9]+$")

// 只选择当前有缺省路由的物理接口。无法确认时停止建连。
func getUplink(ctx context.Context) (net.Interface, netip.Addr, error) {
	raw, err := exec.CommandContext(ctx, "/usr/sbin/netstat", "-rn", "-f", "inet").Output()
	if err != nil {
		return net.Interface{}, netip.Addr{}, unready
	}
	for _, l := range strings.Split(string(raw), "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || f[0] != "default" || !validDevice.MatchString(f[3]) {
			continue
		}
		nic, err := net.InterfaceByName(f[3])
		if err != nil || nic.Flags&net.FlagUp == 0 || nic.Flags&(net.FlagPointToPoint|net.FlagLoopback) != 0 {
			continue
		}
		addrs, _ := nic.Addrs()
		for _, v := range addrs {
			ip, e := netip.ParsePrefix(v.String())
			if e == nil && ip.Addr().Is4() && ip.Addr().IsGlobalUnicast() {
				return *nic, ip.Addr(), nil
			}
		}
	}
	return net.Interface{}, netip.Addr{}, unready
}

type session struct {
	label      string
	active     int
	mu         sync.Mutex
	file       string
	last       time.Time
	live       *tunnel
	lastSilent netip.Addr
}

func (s *session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live != nil {
		s.live.dev.Close()
		s.live = nil
	}
}
func (s *session) expiry() {
	for range time.Tick(15 * time.Second) {
		s.mu.Lock()
		if s.live != nil && time.Since(s.last) > 2*time.Minute && s.active == 0 {
			s.live.dev.Close()
			s.live = nil
		}
		s.mu.Unlock()
	}
}
func transportOrder(silent netip.Addr) []bool {
	prefer6 := silent.Is4()
	return []bool{prefer6, !prefer6}
}
func (s *session) start(ctx context.Context) (*tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return nil, unready
	}
	s.last = time.Now()
	if s.live != nil {
		return s.live, nil
	}
	cfg, err := readConfig(s.file)
	if err != nil {
		return nil, invalid
	}
	nic, ip, err := getUplink(ctx)
	if err != nil {
		return nil, errors.New("当前没有可用的本地网络接口")
	}

	var t *tunnel
	for _, v6 := range transportOrder(s.lastSilent) {
		local := ip
		var peer netip.AddrPort
		lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
		if v6 {
			local, peer, err = native6(lookup, nic, cfg.server)
		} else {
			peer, err = resolvePeer(lookup, cfg.server, s.lastSilent)
		}
		cancel()
		if err != nil || !peer.IsValid() || peer.Addr().String() == os.Getenv("MAIN_IKE_SERVER") {
			continue
		}
		t, err = build(cfg, &scoped{nic: nic, local: local, server: peer})
		if err == nil {
			break
		}
	}
	if t == nil || err != nil {
		return nil, unready
	}
	s.live = t
	return t, nil
}

// 换网后旧套接字可能失效。收到过新包或隧道已更换时，旧请求不能关闭它。
func (s *session) discardIdle(t *tunnel, before uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live != t || t.bind.rx.Load() != before || t.bind.tx.Load() == 0 {
		return false
	}
	s.lastSilent = t.bind.server.Addr()
	t.dev.Close()
	s.live = nil
	return true
}
func (s *session) open(ctx context.Context, host string) (net.Conn, error) {
	var last error = unready
	for i := 0; i < 3 && ctx.Err() == nil; i++ {
		t, err := s.start(ctx)
		if err != nil {
			return nil, err
		}
		attempt := ctx
		cancel := func() {}

		started := time.Now()
		before := t.bind.rx.Load()
		if i < 2 {
			attempt, cancel = context.WithTimeout(ctx, 5500*time.Millisecond)
		}
		c, e := t.open(attempt, host)
		cancel()
		if e == nil {
			return c, nil
		}
		last = e
		if ctx.Err() == nil && time.Since(started) >= 5*time.Second {
			s.discardIdle(t, before)
		}
	}
	return nil, last
}
func (s *session) track(delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active += delta
	s.last = time.Now()
}

type backend func(context.Context, string) (net.Conn, error)

func handle(c net.Conn, dial backend) {
	handleLimited(c, dial, nil)
}

// 先验证目标，再登记连接。返回成功前还要确认用户没有在拨号期间关掉开关。
func handleLimited(c net.Conn, dial backend, capacity *limits) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(c, 16384)
	line, e := br.ReadSlice('\n')
	deny := func(code int) {
		fmt.Fprintf(c, "HTTP/1.1 %d Unavailable\r\nConnection: close\r\nContent-Length: 0\r\n\r\n", code)
	}
	if e != nil || len(line) > 1024 || !strings.HasSuffix(string(line), "\r\n") {
		deny(400)
		return
	}
	parts := strings.Split(strings.TrimSuffix(string(line), "\r\n"), " ")
	if len(parts) != 3 || parts[0] != "CONNECT" || (parts[2] != "HTTP/1.1" && parts[2] != "HTTP/1.0") {
		deny(403)
		return
	}
	host, port, e := net.SplitHostPort(parts[1])
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if e != nil || port != "443" || !allowed(host) {
		deny(403)
		return
	}
	for size := len(line); ; {
		v, err := br.ReadSlice('\n')
		size += len(v)
		if err != nil || size > 16384 {
			deny(431)
			return
		}
		if string(v) == "\r\n" {
			break
		}
	}
	if br.Buffered() > 0 {
		deny(400)
		return
	}
	var guard *gate
	var l *link
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	if capacity != nil {
		guard = capacity.guard
		if guard != nil {
			l = guard.begin(host, c, cancel)
			if l == nil {
				deny(503)
				return
			}
			defer guard.finish(l)
		}
		pool := capacity.forHost(host)
		if pool == nil || !pool.acquire() {
			deny(503)
			return
		}
		defer pool.release()
	}
	c.SetDeadline(time.Now().Add(28 * time.Second))
	if ctx.Err() != nil {
		return
	}
	remote, err := dial(ctx, host)
	if err != nil {
		deny(503)
		return
	}
	defer remote.Close()
	if guard != nil && !guard.attach(l, remote) {
		return
	}
	reply := "HTTP/1.1 200 Connection Established\r\n"

	if sc, ok := remote.(*trackedConn); ok {
		reply += "Proxy-Agent: RouteGuard/1 (" + sc.owner.label + ")\r\n"
	}
	if _, e = io.WriteString(c, reply+"\r\n"); e != nil {
		return
	}
	c.SetDeadline(time.Time{})
	done := make(chan struct{}, 2)
	go func() { io.Copy(c, remote); done <- struct{}{} }()
	go func() { io.Copy(remote, c); done <- struct{}{} }()
	<-done
}

// 三组容量独立，避免单个下载任务占满全部连接。
const activeLimit = 128
const queueLimit = 12
const maxPending = 3*(activeLimit+queueLimit) + 32

type pool struct {
	live    chan struct{}
	waiting chan struct{}
}

func newPool() *pool { return &pool{make(chan struct{}, activeLimit), make(chan struct{}, queueLimit)} }
func (p *pool) acquire() bool {
	select {
	case p.live <- struct{}{}:
		return true
	default:
	}
	select {
	case p.waiting <- struct{}{}:
		defer func() { <-p.waiting }()
	default:
		return false
	}
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case p.live <- struct{}{}:
		return true
	case <-timer.C:
		return false
	}
}
func (p *pool) release() { <-p.live }

type limits struct {
	claude, openai, google *pool
	guard                  *gate
}

func newLimits() *limits { return &limits{newPool(), newPool(), newPool(), nil} }
func (l *limits) forHost(host string) *pool {
	switch service(host) {
	case anthropic:
		return l.claude
	case openAI:
		return l.openai
	case google:
		return l.google
	default:
		return nil
	}
}

// 两组开关只使用一个 WireGuard 会话和一个隧道内解析器。
type routes struct{ only *session }

func unified(file string) routes { return routes{&session{file: file, label: "WireGuard"}} }
func (r routes) pick(host string) *session {
	if !allowed(host) {
		return nil
	}
	return r.only
}

type trackedConn struct {
	net.Conn
	owner *session
	once  sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.owner.track(-1) })
	return err
}
func (r routes) dial(ctx context.Context, host string) (net.Conn, error) {
	s := r.pick(host)
	if s == nil {
		return nil, unready
	}
	s.track(1)
	c, err := s.open(ctx, host)
	if err != nil {
		s.track(-1)
		return nil, err
	}
	return &trackedConn{Conn: c, owner: s}, nil
}
func serveWithDial(listener net.Listener, dial backend) error {
	return serveGuarded(listener, dial, nil)
}
func serveGuarded(listener net.Listener, dial backend, g *gate) error {
	slots := make(chan struct{}, maxPending)
	capacity := newLimits()
	capacity.guard = g
	for {

		slots <- struct{}{}
		c, e := listener.Accept()
		if e != nil {
			<-slots
			return e
		}
		go func(c net.Conn) {
			defer func() { <-slots }()
			handleLimited(c, dial, capacity)
		}(c)
	}
}

// 外部命令只接受配置检查或本机服务。核心没有“不经隧道转发”的模式。
func run() error {
	if len(os.Args) == 3 && os.Args[1] == "--validate" {
		_, err := readConfig(os.Args[2])
		return err
	}
	if len(os.Args) != 2 || os.Args[1] != "--serve" {
		return invalid
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return invalid
	}
	file := filepath.Join(home, ".config", "routeguard", "wg.conf")
	r := unified(file)
	defer r.only.close()
	l, e := net.Listen("tcp4", "127.0.0.1:47871")
	if e != nil {
		return errors.New("无法监听本机代理端口，请确认端口未被占用")
	}
	defer l.Close()
	go r.only.expiry()
	guard := newGate()
	go control(r.only, guard)
	return serveGuarded(l, r.dial, guard)
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
