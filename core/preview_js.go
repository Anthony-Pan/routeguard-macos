// Browser bridge. Build only this file and rules.go, without the native relay.
package main

import "syscall/js"

func simulate(this js.Value, args []js.Value) any {
	if len(args) != 5 || args[2].Int() < 0 || args[2].Int() > int(allGroups) {
		return map[string]any{"error": "无效的开关。Invalid switches."}
	}
	host, list := args[0].String(), args[1].String()
	var extra []string
	if list != "" {
		var err error
		extra, err = parseDomains([]byte(list))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
	}
	names := make([]any, len(extra))
	for i, n := range extra {
		names[i] = n
	}
	d, err := previewDecision(withCustom(extra), host, byte(args[2].Int()), args[3].Bool(), args[4].Bool())
	if err != nil {
		return map[string]any{"hostError": err.Error(), "domains": names}
	}
	return map[string]any{"host": d.Host, "matched": d.Matched, "group": d.Group, "route": d.Route, "reason": d.Reason, "domains": names}
}

func main() {
	catalog := map[string]any{}
	for z, f := range builtins {
		catalog[z] = groupName(f)
	}
	js.Global().Set("routeGuardRules", catalog)
	js.Global().Set("routeGuardPlan", js.FuncOf(simulate))
	select {}
}
