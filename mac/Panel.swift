import AppKit
import Combine
import Darwin
import Foundation
import SwiftUI

// 只在本机监听进程与已安装的核心一致时探测，避免端口被其他程序占用。
func relayOwned() -> Bool {
  let p = Process()
  let out = Pipe()
  p.executableURL = URL(fileURLWithPath: "/usr/sbin/lsof")
  p.arguments = ["-nP", "-t", "-iTCP@127.0.0.1:47871", "-sTCP:LISTEN"]
  p.standardOutput = out
  p.standardError = FileHandle.nullDevice
  do { try p.run() } catch { return false }
  let ids = String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self).split(
    separator: "\n")
  p.waitUntilExit()
  guard p.terminationStatus == 0, ids.count == 1, let pid = Int32(ids[0]) else { return false }
  var bytes = [CChar](repeating: 0, count: 4096)
  guard proc_pidpath(pid, &bytes, UInt32(bytes.count)) > 0 else { return false }
  let actual = URL(fileURLWithPath: String(cString: bytes)).resolvingSymlinksInPath()
  let target = appRoot.appendingPathComponent("RouteGuardRelay")
  guard (try? target.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink) == false
  else { return false }
  return actual.path == target.resolvingSymlinksInPath().path
}

struct Badge: Codable, Equatable {
  var pid: Int32
  var mode: String
  var selected: UInt8
  var applied: UInt8?
  var visible: Bool
  var suspended: Bool
}
final class Preferences: ObservableObject {
  @Published private(set) var switches: Switches
  @Published private(set) var error: String?
  @Published private(set) var mode = menuText("正在启动", "Starting")
  @Published private(set) var checking = false
  @Published private(set) var report: String?
  @Published private(set) var suspended = false
  let path: URL
  let customCount: Int
  var notify: (UInt8) -> Void = { _ in }
  var online = false
  // 切换分组后，旧探测结果不再生效。
  private var testID = UUID()
  init(_ url: URL, customCount: Int) {
    path = url
    self.customCount = customCount
    let saved = Switches.load(url)
    var state = saved ?? .closed
    if customCount == 0 { state.custom = false }
    switches = state
    if saved == nil {
      error = menuText("无法读取保存的开关状态，已阻断所有分组。",
        "Could not read saved switches. All groups are blocked.")
    }
  }
  func change(_ key: WritableKeyPath<Switches, Bool>, _ newValue: Bool) {
    var next = switches
    next[keyPath: key] = newValue
    guard switches != next else { return }
    testID = UUID()
    checking = false
    report = nil
    do {
      try next.store(path)
      error = nil
      switches = next
    } catch {
      switches = .closed
      self.error = menuText("无法保存，已临时阻断。请检查磁盘权限，重启后重新确认开关。",
        "Could not save. Temporarily blocked. Check permissions and verify switches after restart.")
    }
    notify(switches.mask)
  }
  func status(_ text: String, pause: Bool, available: Bool) {
    if mode != text { mode = text }
    if suspended != pause { suspended = pause }
    if online != available {
      online = available
      if !available {
        testID = UUID()
        checking = false
        report = nil
      }
      objectWillChange.send()
    }
  }
  func verify() {
    guard relayOwned() else {
      report = menuText("请先检查本机代理进程", "Check the local relay first")
      return
    }
    guard online, !checking, switches.mask & 3 != 0 else { return }
    let id = UUID()
    let mask = switches.mask
    testID = id
    checking = true
    report = nil
    var sites = [(String, String)]()
    if mask & 1 != 0 { sites.append(("Claude", "claude.ai")) }
    if mask & 2 != 0 { sites += [("Google", "www.google.com"), ("ChatGPT", "chatgpt.com")] }
    let batch = sites
    DispatchQueue.global(qos: .utility).async {
      let results = ProbeResults()
      DispatchQueue.concurrentPerform(iterations: batch.count) { i in
        let p = Process()
        let out = Pipe()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/sandbox-exec")
        // 只允许探测工具连回本机代理。
        let policy =
          #"(version 1) (allow default) (deny network-outbound (remote ip "*:*")) (allow network-outbound (remote tcp "localhost:47871"))"#
        p.arguments = [
          "-p", policy, "/usr/bin/curl", "-q", "--proxy", "http://127.0.0.1:47871", "--noproxy", "",
          "-fsSI", "--max-time", "27", "--output", "/dev/null", "--write-out",
          "%{http_code} %{remote_ip} %{remote_port} %{ssl_verify_result}",
          "https://" + batch[i].1 + "/robots.txt",
        ]
        p.environment = ["PATH": "/usr/bin:/bin:/usr/sbin:/sbin"]
        p.standardOutput = out
        p.standardError = FileHandle.nullDevice
        p.standardInput = FileHandle.nullDevice
        do {
          try p.run()
          let d = out.fileHandleForReading.readDataToEndOfFile()
          p.waitUntilExit()
          if p.terminationStatus == 0
            && String(decoding: d, as: UTF8.self) == "200 127.0.0.1 47871 0"
          {
            return
          }
        } catch {}
        results.fail(batch[i].0)
      }
      DispatchQueue.main.async {
        guard self.testID == id else { return }
        self.checking = false
        let time = DateFormatter.localizedString(from: Date(), dateStyle: .none, timeStyle: .short)
        self.report =
          results.failures.isEmpty
          ? menuText("内置组验证通过 · ", "Built-in tests passed · ") + time
          : menuText("未通过 · ", "Failed · ") + results.failures.sorted().joined(separator: ", ")
      }
    }
  }
}
private final class ProbeResults: @unchecked Sendable {
  private let lock = NSLock()
  private(set) var failures = [String]()
  func fail(_ name: String) {
    lock.lock()
    failures.append(name)
    lock.unlock()
  }
}
struct Panel: View {
  @ObservedObject var model: Preferences
  let accent = Color(red: 0.03, green: 0.56, blue: 0.49)
  private var testLabel: String {
    if model.checking { return menuText("正在测试公开页面…", "Checking public pages…") }
    if let report = model.report { return report }
    if model.suspended { return menuText("Claude 已暂停", "Claude paused") }
    if model.switches.mask == 4 {
      return menuText("不自动访问自定义域名", "Custom sites are never probed")
    }
    return menuText("WireGuard 专线", "WireGuard tunnel")
  }

  private var footer: String {
    if let error = model.error { return error }
    if !model.switches.master {
      return menuText("所有分组均已阻断。打开总开关即可恢复之前的选择。",
        "All groups are blocked. Turn on All groups to restore your previous selection.")
    }
    return menuText("关闭分组会阻断该组的代理连接。关闭 Google 和 OpenAI 可能使 Codex 断线。",
      "Turning off a group closes its proxy connections. Turning off Google & OpenAI may disconnect Codex.")
  }
  func row(
    _ text: String, _ subtitle: String, _ icon: String, _ key: WritableKeyPath<Switches, Bool>,
    _ color: Color
  ) -> some View {
    let enabled = key == \.master || model.switches.master
    let active = enabled && model.switches[keyPath: key]
    return HStack(spacing: 11) {
      Image(systemName: icon).font(.system(size: 15, weight: .medium))
        .foregroundStyle(active ? color : Color.secondary)
        .frame(width: 32, height: 32).background(
          (active ? color : Color.secondary).opacity(0.13), in: RoundedRectangle(cornerRadius: 9))
      VStack(alignment: .leading, spacing: 3) {
        Text(text).font(.system(size: 13, weight: .semibold))
        Text(subtitle).font(.system(size: 11.4)).foregroundStyle(.secondary).lineLimit(1)
          .minimumScaleFactor(0.85)
      }
      Spacer(minLength: 5)
      Toggle(
        text,
        isOn: Binding(
          get: { enabled && model.switches[keyPath: key] }, set: { model.change(key, $0) })
      )
      .labelsHidden().toggleStyle(.switch).controlSize(.regular).tint(accent)
      .accessibilityLabel(text).disabled(!enabled)
    }.frame(height: 46).opacity(enabled ? 1 : 0.57)
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 10) {
      HStack(spacing: 8) {
        Image(systemName: "shield.lefthalf.filled").font(.system(size: 17, weight: .semibold))
          .foregroundStyle(model.switches.mask == 0 ? Color.secondary : accent)
        Text(menuText("专线分流", "RouteGuard")).font(.system(size: 16, weight: .bold, design: .rounded))
        Spacer()
        Circle().fill(
          model.switches.mask == 0 ? Color.secondary : model.online ? accent : Color.orange
        ).frame(width: 7, height: 7)
        Text(model.mode).font(.system(size: 11.5, weight: .medium)).foregroundStyle(.secondary)
      }.padding(.vertical, 3)
      Divider()
      row(menuText("全部线路", "All groups"), menuText("总开关会保留分组选择", "Keeps your group choices"),
        "power", \.master, accent)
      Divider()
      row("Claude", menuText("桌面端、Duet、Code 和网页", "Desktop, Duet, Code and web"),
        "sparkle", \.claude, .orange)
      row(menuText("Google 和 OpenAI", "Google & OpenAI"),
        menuText("搜索、邮箱、ChatGPT 和 Codex", "Search, Gmail, ChatGPT and Codex"), "globe", \.other, .blue)
      if model.customCount > 0 {
        row(menuText("自定义域名", "Custom domains"), menuText.ruleCount(model.customCount),
          "list.bullet", \.custom, accent)
      }
      Divider()
      HStack {
        Text(testLabel).font(.system(size: 11.5, weight: .medium))
          .foregroundStyle(.secondary).lineLimit(2)
        Spacer()
        Button(model.customCount > 0 ? menuText("测试内置组", "Test built-ins") : menuText("测试线路", "Test route")) {
          model.verify()
        }.controlSize(.small)
          .disabled(model.checking || !model.online || model.switches.mask & 3 == 0)
          .help(menuText("只测试已开启的内置组，不访问自定义域名。",
            "Only probes enabled built-in groups. Never visits custom domains."))
      }.frame(height: 27)
      Text(footer)
      .font(.system(size: 12)).foregroundStyle(model.error == nil ? Color.secondary : Color.orange)
      .fixedSize(horizontal: false, vertical: true).frame(minHeight: 34, alignment: .topLeading)
    }.padding(16).frame(width: 340, alignment: .leading)
  }
}
final class MenuController: NSObject {
  let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
  private let popup = NSPopover()
  let model: Preferences
  private var last: Badge?
  private let record: URL
  private var observer: NSObjectProtocol?
  init(_ prefs: Preferences, record: URL) {
    self.model = prefs
    self.record = record
    super.init()
    item.autosaveName = "org.routeguard.macos.routes"
    item.isVisible = true
    if let b = item.button {
      b.title = menuText(" 分流", " Routes")
      b.font = NSFont.systemFont(ofSize: 11.5, weight: .semibold)
      b.imagePosition = .imageLeading
      b.setAccessibilityLabel(menuText("专线开关", "RouteGuard switches"))
      b.target = self
      b.action = #selector(show)
    }
    let vc = NSHostingController(rootView: Panel(model: model))
    popup.behavior = .transient
    popup.animates = false
    popup.contentViewController = vc
    popup.contentSize = vc.view.fittingSize
    observer = DistributedNotificationCenter.default().addObserver(
      forName: .init("org.routeguard.macos.showControls"), object: nil, queue: .main
    ) { [weak self] _ in
      guard let self, !self.popup.isShown else { return }
      self.show()
    }
  }
  @objc func show() {
    guard let b = item.button else { return }
    if popup.isShown {
      popup.performClose(nil)
      return
    }
    popup.show(relativeTo: b.bounds, of: b, preferredEdge: .minY)
    popup.contentViewController?.view.window?.makeKey()
  }
  func display(_ mode: String, _ applied: UInt8?, _ paused: Bool, _ available: Bool) {
    model.status(mode, pause: paused, available: available)
    let m = model.switches.mask
    let new = Badge(
      pid: getpid(), mode: mode, selected: m, applied: applied,
      visible: item.isVisible && item.button?.window != nil, suspended: paused)
    guard last != new else { return }
    last = new
    let symbol =
      m == 0 ? "shield.slash" : (available ? "shield.lefthalf.filled" : "exclamationmark.shield")
    let icon = NSImage(systemSymbolName: symbol, accessibilityDescription: menuText("专线分流", "RouteGuard"))
    icon?.isTemplate = true
    item.button?.image = icon
    item.button?.toolTip = menuText("专线分流 · ", "RouteGuard · ") + mode + "\n"
      + menuText.summary(m, custom: model.customCount > 0)
    try? JSONEncoder().encode(new).write(to: record, options: .atomic)
  }
}
