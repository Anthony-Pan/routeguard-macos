package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDomainInput(t *testing.T) {
	given := "\ufeff# Team services\r\nDOCS.Example.org. \r\n  files.example.com\r\n"
	got, err := parseDomains([]byte(given))
	if err != nil || strings.Join(got, ",") != "docs.example.org,files.example.com" {
		t.Fatalf("unexpected normalization %v %v", got, err)
	}
	for _, v := range []string{
		"", "# comment", "*.example.org", ".example.org", "https://docs.example.org/a",
		"service.test:443", "user@example.org", "localhost", "example.local", "example.lan",
		"127.0.0.1", "192.0.2.31", "10.2", "com", "co.uk", "github.io", "site.invalid",
		"example..org", "bücher.de", "EXAMPLE.ORG..", "api.openai.com", "openaimerge.com", "CHATGPT.COM.",
		"a.example.org\nA.EXAMPLE.ORG.", "a.example.org\nexample.org", "example.org\na.example.org",
		"invalid line containing private data", "ab.example.org # inline", strings.Repeat("a", 64) + ".net",
	} {
		_, err := parseDomains([]byte(v))
		if err == nil {
			t.Errorf("unexpectedly accepted %q", v)
		}
		if err != nil && len(v) > 8 && strings.Contains(err.Error(), v) {
			t.Errorf("included input in diagnostic")
		}
	}
	var many []string
	for i := 0; i < 65; i++ {
		many = append(many, "d"+strings.Repeat("a", i%32)+string(rune('a'+i/32))+".example.org")
	}
	if _, err := parseDomains([]byte(strings.Join(many, "\n"))); err == nil {
		t.Fatal("accepted too many rules")
	}
}
func TestRoutePlan(t *testing.T) {
	rules := withCustom([]string{"docs.example.org"})
	tests := []struct {
		host, wantRule, wantGroup string
		mask                      byte
		unavailable, explicit     bool
		want                      string
	}{
		{"api.DOCS.EXAMPLE.org.", "docs.example.org", "custom", 7, false, false, "tunnel"},
		{"docs.example.org", "docs.example.org", "custom", 3, false, false, "blocked"},
		{"api.docs.example.org", "docs.example.org", "custom", 4, true, false, "blocked"},
		{"notdocs.example.org", "", "", 0, true, false, "system"},
		{"docs.example.org.net", "", "", 7, false, true, "blocked"},
		{"claude.ai", "claude.ai", "claude", 4, false, false, "blocked"},
		{"login.openai.com", "openai.com", "google-openai", 2, false, false, "tunnel"},
		{"mail.google.com", "google.com", "google-openai", 7, true, false, "blocked"},
		{"api.anthropic.com", "anthropic.com", "claude", 1, false, true, "tunnel"},
	}
	for _, tt := range tests {
		r, err := previewDecision(rules, tt.host, tt.mask, tt.unavailable, tt.explicit)
		if err != nil || r.Route != tt.want || r.Matched != tt.wantRule || r.Group != tt.wantGroup {
			t.Errorf("%s got %+v, %v", tt.host, r, err)
		}
	}
	for _, bad := range []string{"", ".example.org", "https://example.org", "example.org:80", "a..example.com", "example.org..", "user@domain.com", "192.0.2.3"} {
		if _, err := previewDecision(rules, bad, 7, false, false); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if len(zoneMap) != 39 || allowed("docs.example.org") {
		t.Fatal("preview changed running policy")
	}
}

func TestPolicyFiles(t *testing.T) {
	b, err := os.ReadFile("../browser/route.pac")
	if err != nil || !bytes.Equal(b, renderPAC(nil)) {
		t.Fatal("regenerate browser/route.pac with --pac")
	}
	var listed []string
	data, err := os.ReadFile("../browser/domains.json")
	if err != nil || json.Unmarshal(data, &listed) != nil || len(listed) != len(zoneMap) {
		t.Fatal("check browser/domains.json")
	}
	for _, src := range []string{"", "example.org\nteam.example.net\n"} {
		dir := t.TempDir()
		if e := os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(filepath.Join(dir, "browser"), 0700); e != nil {
			t.Fatal(e)
		}
		var extra []string
		if src != "" {
			extra, err = parseDomains([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := writePolicy(dir, extra); err != nil {
			t.Fatal(err)
		}
		if err := writePolicy(dir, extra); err == nil {
			t.Fatal("overwrote existing policy")
		}
		if rules, e := installedPolicy(dir); e != nil || len(rules) != 39+len(extra) {
			t.Fatalf("installed policy %v", e)
		}
		for _, path := range []string{"browser/route.pac", "route.pac", "custom.txt"} {
			full := filepath.Join(dir, path)
			old, err := os.ReadFile(full)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(full, []byte("unexpected.example.org\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = installedPolicy(dir); err == nil {
				t.Fatalf("accepted modified %s", path)
			}
			if err = os.WriteFile(full, old, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err = os.Remove(filepath.Join(dir, "custom.txt")); err != nil {
			t.Fatal(err)
		}
		if _, err = installedPolicy(dir); err == nil {
			t.Fatal("missing installed rules accepted")
		}
	}
}

func TestPrivateListInput(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(file, []byte("team.example.org\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readDomains(link); err == nil {
		t.Fatal("symlink")
	}
	if _, err := readDomains(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(file, filepath.Join(dir, "other.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := readDomains(file); err == nil {
		t.Fatal("hard link")
	}
	if _, err := parseDomains([]byte(strings.Repeat("#", 9000) + "\nexample.org")); err == nil {
		t.Fatal("oversized list")
	}
}
