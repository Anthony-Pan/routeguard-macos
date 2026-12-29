package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

var invalid = errors.New("配置不可用，请检查 WireGuard 文件、权限和字段")
var unready = errors.New("专线当前不可用，已拒绝转发")

type settings struct {
	address, resolver    netip.Addr
	server               string
	private, public, psk string
	mtu                  int
}

// 只读当前用户拥有的普通文件，不跟随符号链接，不执行任何配置脚本。
func readConfig(file string) (settings, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return settings{}, invalid
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Sys().(*syscall.Stat_t).Nlink != 1 || st.Size() > 32768 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return settings{}, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, 32769))
	if err != nil || len(data) > 32768 {
		return settings{}, invalid
	}
	defer clear(data)
	return parse(string(data))
}
func parse(s string) (settings, error) {
	cfg := settings{mtu: 1280}
	section := ""
	gotPeer, all := false, false
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(s, "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if line == "[Interface]" && section == "" {
			section = "i"
			continue
		}
		if line == "[Peer]" && section == "i" && !gotPeer {
			section = "p"
			gotPeer = true
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return settings{}, invalid
		}
		k = section + "." + strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if seen[k] || v == "" {
			return settings{}, invalid
		}
		seen[k] = true
		switch k {
		case "i.privatekey", "p.publickey", "p.presharedkey":
			raw, e := base64.StdEncoding.DecodeString(v)
			if e != nil || len(raw) != 32 || string(raw) == string(make([]byte, 32)) {
				return settings{}, invalid
			}
			h := hex.EncodeToString(raw)
			clear(raw)
			switch k {
			case "i.privatekey":
				cfg.private = h
			case "p.publickey":
				cfg.public = h
			case "p.presharedkey":
				cfg.psk = h
			}
		case "i.address", "i.dns":
			for _, item := range strings.Split(v, ",") {
				a, _, _ := strings.Cut(strings.TrimSpace(item), "/")
				ip, e := netip.ParseAddr(a)
				if e != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
					continue
				}
				if k == "i.address" {
					cfg.address = ip
				} else {
					cfg.resolver = ip
				}
				break
			}
		case "p.allowedips":
			for _, item := range strings.Split(v, ",") {
				if strings.TrimSpace(item) == "0.0.0.0/0" {
					all = true
				}
			}
		case "p.endpoint":
			host, port, e := net.SplitHostPort(v)
			n, e2 := strconv.ParseUint(port, 10, 16)
			if e != nil || e2 != nil || n == 0 || !validPeer(host) {
				return settings{}, invalid
			}
			cfg.server = net.JoinHostPort(strings.ToLower(host), port)
		case "i.mtu":
			if i, e := strconv.Atoi(v); e == nil && i >= 1100 && i < cfg.mtu {
				cfg.mtu = i
			}
		case "p.persistentkeepalive", "i.listenport", "i.table":

		default:
			return settings{}, invalid
		}
	}
	if !gotPeer || !all || !cfg.address.IsValid() || cfg.server == "" || cfg.private == "" || cfg.public == "" {
		return settings{}, invalid
	}

	if !cfg.resolver.IsValid() {
		return settings{}, invalid
	}
	return cfg, nil
}

// 只允许供应商网关名或公开 IPv4。普通业务域名只在隧道内解析。
var flowName = regexp.MustCompile("^(?:[a-z0-9-]+[.])+(?:flow[.]host|flowvpn[.]com|flowssl[.]com)$")

func validPeer(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return public(ip)
	}
	return flowName.MatchString(strings.ToLower(h))
}
func public(ip netip.Addr) bool {
	return ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}
func routable6(v netip.Addr) bool {
	return v.Is6() && v.IsGlobalUnicast() && !v.Is4In6() && !v.IsPrivate() && netip.MustParsePrefix("2000::/3").Contains(v)
}
func native6(ctx context.Context, nic net.Interface, server string) (netip.Addr, netip.AddrPort, error) {
	var zero netip.Addr
	var none netip.AddrPort
	host, port, err := net.SplitHostPort(server)
	if err != nil || !flowName.MatchString(host) {
		return zero, none, invalid
	}
	addrs, err := nic.Addrs()
	if err != nil {
		return zero, none, unready
	}
	var local netip.Addr
	for _, a := range addrs {
		v, e := netip.ParsePrefix(a.String())
		if e == nil && routable6(v.Addr()) {
			local = v.Addr()
			break
		}
	}
	if !local.IsValid() {
		return zero, none, unready
	}
	p, _ := strconv.Atoi(port)
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip6", host)
	if err != nil {
		return zero, none, unready
	}
	for _, v := range ips {
		if routable6(v) && v.String() != os.Getenv("MAIN_IKE_SERVER") {
			return local, netip.AddrPortFrom(v, uint16(p)), nil
		}
	}
	return zero, none, unready
}
func resolvePeer(ctx context.Context, server string, previous netip.Addr) (netip.AddrPort, error) {
	if addr, e := netip.ParseAddrPort(server); e == nil && public(addr.Addr()) && addr.Addr().String() != os.Getenv("MAIN_IKE_SERVER") {
		return addr, nil
	}
	host, port, err := net.SplitHostPort(server)
	if err != nil || !flowName.MatchString(host) {
		return netip.AddrPort{}, invalid
	}

	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return netip.AddrPort{}, unready
	}
	p, _ := strconv.Atoi(port)
	return choosePeer(ips, uint16(p), os.Getenv("MAIN_IKE_SERVER"), previous)
}
func choosePeer(ips []netip.Addr, port uint16, main string, previous netip.Addr) (netip.AddrPort, error) {
	var fallback netip.Addr
	for _, v := range ips {
		ip := v.Unmap()
		if !public(ip) || ip.String() == main {
			continue
		}
		if ip == previous {
			fallback = ip
			continue
		}
		return netip.AddrPortFrom(ip, port), nil
	}
	if fallback.IsValid() {
		return netip.AddrPortFrom(fallback, port), nil
	}
	return netip.AddrPort{}, unready
}

// 只向选定的对端发包，绑定物理接口，绑定校验失败就关闭。
type scoped struct {
	tx, rx, refused, failures atomic.Uint64
	mu                        sync.RWMutex
	nic                       net.Interface
	local                     netip.Addr
	server                    netip.AddrPort
	sock                      *net.UDPConn
}

func (b *scoped) BatchSize() int { return 1 }
func (b *scoped) SetMark(n uint32) error {
	if n != 0 {
		return unready
	}
	return nil
}
func (b *scoped) ParseEndpoint(s string) (conn.Endpoint, error) {
	addr, e := netip.ParseAddrPort(s)
	if e != nil || addr != b.server {
		return nil, unready
	}
	return &conn.StdNetEndpoint{AddrPort: addr}, nil
}
func (b *scoped) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sock != nil {
		return nil, 0, conn.ErrBindAlreadyOpen
	}
	network, level, option := "udp4", unix.IPPROTO_IP, unix.IP_BOUND_IF
	if b.server.Addr().Is6() {
		network, level, option = "udp6", unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF
	}
	if b.local.Is6() != b.server.Addr().Is6() {
		return nil, 0, unready
	}
	lc := net.ListenConfig{Control: func(network, address string, c syscall.RawConn) error {
		var inner error
		err := c.Control(func(fd uintptr) {
			inner = unix.SetsockoptInt(int(fd), level, option, b.nic.Index)
			if inner == nil {
				val, err := unix.GetsockoptInt(int(fd), level, option)
				if err != nil || val != b.nic.Index {
					inner = unready
				}
			}
		})
		if err != nil {
			return err
		}
		return inner
	}}
	p, err := lc.ListenPacket(context.Background(), network, netip.AddrPortFrom(b.local, port).String())
	if err != nil {
		return nil, 0, unready
	}
	c := p.(*net.UDPConn)
	b.sock = c
	receive := func(pkts [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		for {
			n, source, err := c.ReadFromUDPAddrPort(pkts[0])
			if err != nil {
				return 0, err
			}
			if source != b.server {
				b.refused.Add(1)
				continue
			}
			b.rx.Add(1)
			sizes[0] = n
			eps[0] = &conn.StdNetEndpoint{AddrPort: source}
			return 1, nil
		}
	}
	return []conn.ReceiveFunc{receive}, uint16(c.LocalAddr().(*net.UDPAddr).Port), nil
}
func (b *scoped) Send(pkts [][]byte, ep conn.Endpoint) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.sock == nil {
		return net.ErrClosed
	}
	if ep.DstToString() != b.server.String() {
		return unready
	}
	for _, pkt := range pkts {
		b.tx.Add(1)
		if _, err := b.sock.WriteToUDPAddrPort(pkt, b.server); err != nil {
			b.failures.Add(1)
			return err
		}
	}
	return nil
}
func (b *scoped) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sock == nil {
		return nil
	}
	e := b.sock.Close()
	b.sock = nil
	return e
}

type tunnel struct {
	dev   *device.Device
	stack *netstack.Net
	bind  *scoped
}

func build(cfg settings, b *scoped) (*tunnel, error) { return buildOnPort(cfg, b, 0) }
func buildOnPort(cfg settings, b *scoped, port uint16) (*tunnel, error) {
	tun, stack, err := netstack.CreateNetTUN([]netip.Addr{cfg.address}, []netip.Addr{cfg.resolver}, cfg.mtu)
	if err != nil {
		return nil, unready
	}
	dev := device.NewDevice(tun, b, device.NewLogger(device.LogLevelSilent, ""))
	ipc := "private_key=" + cfg.private + "\nreplace_peers=true\npublic_key=" + cfg.public + "\n"
	if cfg.psk != "" {
		ipc += "preshared_key=" + cfg.psk + "\n"
	}
	ipc += fmt.Sprintf("endpoint=%s\nallowed_ip=0.0.0.0/0\n", b.server)
	ipc = fmt.Sprintf("listen_port=%d\n", port) + ipc
	if dev.IpcSet(ipc) != nil || dev.Up() != nil {
		dev.Close()
		return nil, unready
	}
	return &tunnel{dev, stack, b}, nil
}

// 外层只有受约束的 UDP 套接字，业务目标的 TCP 连接只经用户态协议栈建立。
func (t *tunnel) open(ctx context.Context, host string) (net.Conn, error) {
	answers, err := t.stack.LookupContextHost(ctx, host)
	if err != nil {
		return nil, errors.New("隧道内域名解析失败")
	}
	for _, a := range answers {
		ip, e := netip.ParseAddr(a)
		if e != nil || !public(ip) {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, 7*time.Second)
		c, e := t.stack.DialContextTCPAddrPort(attempt, netip.AddrPortFrom(ip, 443))
		cancel()
		if e == nil {
			return c, nil
		}
	}
	return nil, unready
}
