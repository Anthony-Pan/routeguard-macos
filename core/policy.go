package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

var errList = errors.New("无法读取域名清单。请使用当前用户的普通文本文件，不能使用链接。Use an owned, regular text file.")
var errRules = errors.New("安装的域名规则缺失或不一致，已停止转发。Missing or inconsistent installed rules.")

// Never echo the supplied path, list contents or parser input in diagnostics.
func readRuleFile(path string, private bool, max int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errList
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errList
	}
	if info.Size() > max {
		if private {
			return nil, errRules
		}
		return nil, errors.New("域名清单超过 8 KiB。Domain list exceeds 8 KiB.")
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Nlink != 1 || stat.Uid != uint32(os.Getuid()) || private && info.Mode().Perm()&0077 != 0 {
		return nil, errList
	}
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil || int64(len(data)) > max {
		return nil, errList
	}
	return data, nil
}

func readDomains(path string) ([]string, error) {
	data, err := readRuleFile(path, false, maxDomainBytes)
	if err != nil {
		return nil, err
	}
	return parseDomains(data)
}

func renderPAC(extra []string) []byte {
	// Generated from the same mapping used for CONNECT. Never add a DIRECT
	// fallback to the PROXY return value, even when a group is switched off.
	b := slices.Sorted(maps.Keys(withCustom(extra)))
	data, _ := json.MarshalIndent(b, "  ", "  ")
	return []byte("function FindProxyForURL(url, host) {\n  var zones = " + string(data) + ";\n" +
		"  var name = host.toLowerCase().replace(/[.]+$/, \"\");\n" +
		"  for (var i = 0; i < zones.length; i++) {\n" +
		"    if (name === zones[i] || name.slice(-zones[i].length - 1) === \".\" + zones[i]) {\n" +
		"      return \"PROXY 127.0.0.1:47871\";\n" +
		"    }\n  }\n  return \"DIRECT\";\n}\n")
}

func writePolicy(dir string, extra []string) error {
	for _, path := range []string{dir, filepath.Join(dir, "browser")} {
		s, err := os.Lstat(path)
		if err != nil || !s.IsDir() || s.Mode().Perm()&0077 != 0 || s.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return errRules
		}
	}
	pac := renderPAC(extra)
	for _, part := range []struct {
		file string
		data []byte
	}{
		{"custom.txt", []byte(strings.Join(extra, "\n"))},
		{"route.pac", pac}, {"browser/route.pac", pac},
	} {
		f, e := os.OpenFile(filepath.Join(dir, part.file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return errRules
		}
		_, e = f.Write(part.data)
		if closeErr := f.Close(); e != nil || closeErr != nil {
			return errRules
		}
	}
	return nil
}

func installedPolicy(dir string) (zoneTable, error) {
	data, err := readRuleFile(filepath.Join(dir, "custom.txt"), true, maxDomainBytes)
	if err != nil {
		return nil, errRules
	}
	var extra []string
	if len(data) > 0 {
		extra, err = parseDomains(data)
		if err != nil || strings.Join(extra, "\n") != string(data) {
			return nil, errRules
		}
	}
	expected := renderPAC(extra)
	for _, name := range []string{"route.pac", "browser/route.pac"} {
		got, e := readRuleFile(filepath.Join(dir, name), true, 32768)
		if e != nil || !bytes.Equal(got, expected) {
			return nil, errRules
		}
	}
	return withCustom(extra), nil
}

func plan(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("domains", "", "")
	off := flags.String("off", "", "")
	down := flags.Bool("offline", false, "")
	explicit := flags.Bool("explicit", false, "")
	raw := flags.Bool("json", false, "")
	errUsage := errors.New("用法 / Usage: ./routeguard plan [--domains FILE] [--off claude,google-openai,custom|all] [--offline] [--explicit] [--json] HOST ...")
	if flags.Parse(args) != nil || flags.NArg() == 0 || flags.NArg() > 128 {
		return errUsage
	}
	mask := allGroups
	if *off != "" {
		for _, group := range strings.Split(*off, ",") {
			switch group {
			case "claude":
				mask &^= 1
			case "google-openai":
				mask &^= 2
			case "custom":
				mask &^= 4
			case "all":
				mask = 0
			default:
				return errUsage
			}
		}
	}
	var extra []string
	if *file != "" {
		var err error
		extra, err = readDomains(*file)
		if err != nil {
			return err
		}
	}
	zones := withCustom(extra)
	var results []decision
	for _, host := range flags.Args() {
		row, err := previewDecision(zones, host, mask, *down, *explicit)
		if err != nil {
			return err
		}
		results = append(results, row)
	}
	if *raw {
		return json.NewEncoder(out).Encode(results)
	}
	fmt.Fprintln(out, "离线预演 / Simulation only · HTTPS :443 · no connections or DNS")
	for _, r := range results {
		labels := map[string]string{"system": "系统默认 / system", "tunnel": "专线 / tunnel", "blocked": "拒绝 / blocked"}
		fmt.Fprintf(out, "%s → %s [%s] %s %s\n", r.Host, labels[r.Route], r.Reason, r.Group, r.Matched)
	}
	return nil
}
