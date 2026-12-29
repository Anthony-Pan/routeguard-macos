package main

import (
	"strings"
	"testing"
)

func TestDomainSeparation(t *testing.T) {
	for zone := range zoneMap {
		for _, v := range []string{zone, "a.b." + zone} {
			if !allowed(v) {
				t.Fatal("缺少匹配", v)
			}
		}
		for _, v := range []string{"unrelated" + zone, zone + ".example.org", "user@" + zone, zone + "..", "." + zone, strings.Repeat("x", 64) + "." + zone} {
			if allowed(v) {
				t.Fatal("匹配了错误的域名", v)
			}
		}
	}
	for _, v := range []string{"api.anthropic.com", "api.openai.com", "chatgpt.com", "www.google.com", "gemini.google.com"} {
		if !allowed(v) {
			t.Fatal("缺少匹配", v)
		}
	}
	for _, v := range []string{"localhost", "example.org", "github.com", "flowvpn.com", "169.254.169.254", "127.0.0.1", "gemini.com"} {
		if allowed(v) {
			t.Fatal("范围外的域名", v)
		}
	}
}
