package main

// Shared by the macOS relay, CLI dry run and the browser's WebAssembly preview.
// This file has no filesystem, socket, proxy, account or configuration access.
import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

type family uint8

const (
	unknown family = iota
	anthropic
	openAI
	google
	custom
)

// 编译时默认域名。由同一个表生成安装时的 PAC 和离线预演。
var builtins = zoneTable{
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

var zoneMap = builtins

func service(host string) family {
	_, f := zoneMap.match(host)
	return f
}

var validLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func allowed(s string) bool {
	return validHost(s) && service(s) != unknown
}

const (
	maxDomainBytes      = 8192
	maxCustom           = 64
	allGroups      byte = 7
)

type zoneTable map[string]family

func (zones zoneTable) match(host string) (string, family) {
	for {
		if f, ok := zones[host]; ok {
			return host, f
		}
		_, rest, found := strings.Cut(host, ".")
		if !found {
			return "", unknown
		}
		host = rest
	}
}

// Only the installed relay takes ownership of its table, before listening.
// A preview never changes the compiled defaults or a running process.
func withCustom(extra []string) zoneTable {
	zones := maps.Clone(builtins)
	for _, z := range extra {
		zones[z] = custom
	}
	return zones
}

func groupBit(f family) byte {
	switch f {
	case anthropic:
		return 1
	case google, openAI:
		return 2
	case custom:
		return 4
	}
	return 0
}

func groupName(f family) string {
	switch groupBit(f) {
	case 1:
		return "claude"
	case 2:
		return "google-openai"
	case 4:
		return "custom"
	}
	return ""
}

func validHost(name string) bool {
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !validLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func normalizeDomain(raw string) (string, bool) {
	// Check ASCII before case conversion. A URL, IP literal, wildcard, port
	// or credentials must never be mistaken for a suffix selection.
	for _, b := range []byte(raw) {
		if b >= 128 {
			return "", false
		}
	}
	s := strings.TrimSuffix(strings.ToLower(raw), ".")
	if !validHost(s) || !strings.Contains(s, ".") {
		return "", false
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", false
	}
	tld := s[strings.LastIndexByte(s, '.')+1:]
	if tld[0] < 'a' || tld[0] > 'z' {
		return "", false
	}
	return s, true
}

func parseDomains(data []byte) ([]string, error) {
	if len(data) > maxDomainBytes {
		return nil, errors.New("域名清单超过 8 KiB。Domain list exceeds 8 KiB.")
	}
	var out []string
	zones := maps.Clone(builtins)
	for i, raw := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		domain, ok := normalizeDomain(line)
		if !ok {
			return nil, fmt.Errorf("第 %d 行需要纯 ASCII 域名。Line %d needs a plain ASCII domain.", i+1, i+1)
		}
		suffix, icann := publicsuffix.PublicSuffix(domain)
		// Reject unrecognized top-level domains, including local names, and
		// registry-wide rules (co.uk) or shared hosting suffixes (github.io).
		if suffix == domain || (!icann && !strings.Contains(suffix, ".")) {
			return nil, fmt.Errorf("第 %d 行不能是公共后缀或未知顶级域名。Public or unknown suffix on line %d.", i+1, i+1)
		}
		for z := range zones {
			if domain == z || strings.HasSuffix(domain, "."+z) || strings.HasSuffix(z, "."+domain) {
				return nil, fmt.Errorf("第 %d 行与其他规则重复或重叠。Overlapping rule on line %d.", i+1, i+1)
			}
		}
		if len(out) >= maxCustom {
			return nil, errors.New("最多 64 条自定义规则。Up to 64 custom rules.")
		}
		zones[domain] = custom
		out = append(out, domain)
	}
	if len(out) == 0 {
		return nil, errors.New("清单内没有域名。No domains found.")
	}
	slices.Sort(out)
	return out, nil
}

type decision struct {
	Host    string `json:"host"`
	Matched string `json:"matched"`
	Group   string `json:"group"`
	Route   string `json:"route"`
	Reason  string `json:"reason"`
}

func previewDecision(zones zoneTable, raw string, mask byte, down, explicit bool) (decision, error) {
	host, ok := normalizeDomain(raw)
	if !ok {
		return decision{}, errors.New("请输入纯域名，不含协议或路径。Expected a plain domain.")
	}
	z, f := zones.match(host)
	d := decision{Host: host, Matched: z, Group: groupName(f)}
	switch {
	case f == unknown && explicit:
		d.Route, d.Reason = "blocked", "unlisted-proxy"
	case f == unknown:
		d.Route, d.Reason = "system", "not-listed"
	case mask&groupBit(f) == 0:
		d.Route, d.Reason = "blocked", "switch-off"
	case down:
		d.Route, d.Reason = "blocked", "tunnel-down"
	default:
		d.Route, d.Reason = "tunnel", "allowed"
	}
	return d, nil
}
