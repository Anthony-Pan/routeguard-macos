import AppKit
import Darwin
import Foundation

umask(0o077)
let guardState = Guard(at: appRoot.appendingPathComponent("paused.json"))
if CommandLine.arguments.contains("--resume") {
  guardState.resume()
  exit(guardState.pauseCount == 0 ? 0 : 1)
}
// Refuse to advertise a PAC file that disagrees with the installed relay.
let verifier = Process()
verifier.executableURL = appRoot.appendingPathComponent("RouteGuardRelay")
verifier.arguments = ["--verify-policy", appRoot.path]
verifier.standardError = FileHandle.nullDevice
do { try verifier.run() } catch { exit(2) }
verifier.waitUntilExit()
guard verifier.terminationStatus == 0,
  let domains = try? String(contentsOf: appRoot.appendingPathComponent("custom.txt"), encoding: .utf8),
  let pac = try? Data(contentsOf: appRoot.appendingPathComponent("route.pac")), !pac.isEmpty
else { exit(2) }
signal(SIGPIPE, SIG_IGN)
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let local = PACProvider(pac)
let route = RouteProcess()
let prefs = Preferences(appRoot.appendingPathComponent("switches.json"),
  customCount: domains.split(separator: "\n").count)
let menu = MenuController(prefs, record: appRoot.appendingPathComponent("menu-state.json"))
func refresh() {
  let state: String
  if prefs.switches.mask == 0 {
    state = menuText("已阻断", "Blocked")
  } else if guardState.blocked {
    state = menuText("已暂停", "Paused")
  } else if route.offline {
    state = menuText("无网络", "Offline")
  } else if !route.installed {
    state = menuText("正在连接", "Connecting")
  } else if guardState.pauseCount > 0 && prefs.switches.claude {
    state = menuText("Claude 已暂停", "Claude paused")
  } else {
    state = menuText("按需连接", "On demand")
  }
  menu.display(state, route.accepted, guardState.pauseCount > 0, route.canConnect)
}
func tick() {
  guardState.update(lid: lidClosed(), lock: isLocked())
  refresh()
}
guardState.monitorNative = FileManager.default.fileExists(
  atPath: appRoot.appendingPathComponent("pause-native").path)
if guardState.monitorNative { guardState.networkPermit = { route.permit($0) } }
route.changed = { tick() }
guardState.onBlock = { route.restrict($0) }
prefs.notify = { mask in
  route.apply(mask)
  tick()
}
route.apply(prefs.switches.mask)
local.start()
guardState.start()
route.restrict(guardState.blocked)
route.run()
refresh()
let statusTimer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { _ in refresh() }
app.run()
