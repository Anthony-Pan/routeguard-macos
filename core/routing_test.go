package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"testing"
	"time"
)

func TestRouting(t *testing.T) {
	r := unified("testdata/absent.conf")
	var want []string
	raw, e := os.ReadFile("../browser/domains.json")
	if e != nil || json.Unmarshal(raw, &want) != nil || len(want) != 39 || len(zoneMap) != len(want) {
		t.Fatal("域名清单与分流表不一致")
	}
	for _, z := range want {
		dst := r.only
		for _, x := range []string{z, "test." + z, "a.b." + z} {
			if r.pick(x) != dst {
				t.Fatal("选错线路", x)
			}
		}
		for _, x := range []string{"invalid" + z, z + ".invalid", "@" + z, "." + z} {
			if r.pick(x) != nil {
				t.Fatal("错误匹配了规则以外的域名", x)
			}
		}
	}
	for _, host := range []string{"api.anthropic.com", "chatgpt.com", "www.google.com"} {
		if _, err := r.dial(context.Background(), host); err == nil || r.only.active != 0 || r.only.last.IsZero() {
			t.Fatal("发生回退或未清除活动计数")
		}
		r.only.last = time.Time{}
	}
	t.Log("已验证 39 组域名、子域名、单一会话和无配置时阻断")
}
func TestSkipMain(t *testing.T) {
	v := []netip.Addr{netip.MustParseAddr("192.0.2.7"), netip.MustParseAddr("192.0.2.9"), netip.MustParseAddr("192.0.2.11")}
	m := v[0].String()
	p, e := choosePeer(v, 443, m, netip.Addr{})
	if e != nil || p.Addr() != v[1] {
		t.Fatal("没有跳过保留网关")
	}
	p, e = choosePeer(v, 443, m, v[1])
	if e != nil || p.Addr() != v[2] {
		t.Fatal("没有跳过无响应网关")
	}
	if _, e = choosePeer(v[:1], 443, m, netip.Addr{}); e == nil {
		t.Fatal("只有保留网关时应阻断")
	}
}

func TestUplinkFamilies(t *testing.T) {
	if transportOrder(netip.Addr{})[0] || !transportOrder(netip.MustParseAddr("192.0.2.12"))[0] {
		t.Fatal("传输顺序不正确")
	}
	last := netip.MustParseAddr("2001:db8::1")
	seq := transportOrder(last)
	if len(seq) != 2 || seq[0] || !seq[1] {
		t.Fatal("超时后未更换传输方式")
	}
	for _, addr := range []string{"::1", "::", "fc00::1", "fe80::2", "::ffff:10.0.0.1", "ff02::1", "64:ff9b::c000:201"} {
		if routable6(netip.MustParseAddr(addr)) {
			t.Fatal("错误的地址")
		}
	}
}
