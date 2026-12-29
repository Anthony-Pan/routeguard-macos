import AppKit
import Darwin
import IOKit
import Security

struct Identity: Codable, Hashable {
  let pid: Int32
  let sec: UInt64
  let usec: UInt64
}
struct Running {
  let key: Identity
  let stopped: Bool
}
func process(_ pid: Int32) -> Running? {
  guard pid > 1, pid != getpid() else { return nil }
  var b = proc_bsdinfo()
  let sz = Int32(MemoryLayout<proc_bsdinfo>.size)
  guard proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &b, sz) == sz, b.pbi_uid == getuid(),
    b.pbi_status != SZOMB
  else { return nil }
  return Running(
    key: Identity(pid: pid, sec: b.pbi_start_tvsec, usec: b.pbi_start_tvusec),
    stopped: b.pbi_status == SSTOP)
}
// 仅匹配当前用户且通过厂商签名校验的进程，不能只凭文件名暂停。
func isAnthropicProcess(_ pid: Int32) -> Bool {
  let attrs = [kSecGuestAttributePid as String: NSNumber(value: pid)] as CFDictionary
  var code: SecCode?
  guard SecCodeCopyGuestWithAttributes(nil, attrs, [], &code) == errSecSuccess,
    let c = code, let r = vendorRequirement
  else { return false }
  return SecCodeCheckValidity(c, [], r) == errSecSuccess
}
let vendorRequirement: SecRequirement? = {
  var r: SecRequirement?
  let s = "anchor apple generic and certificate leaf[subject.OU] = \"Q6L2SF6YDW\""
  guard SecRequirementCreateWithString(s as CFString, [], &r) == errSecSuccess else { return nil }
  return r
}()
func runningUsers() -> [Running] {
  let capacity = max(2048, Int(proc_listallpids(nil, 0)) + 512)
  var ps = [Int32](repeating: 0, count: capacity)
  let count = ps.withUnsafeMutableBytes { proc_listallpids($0.baseAddress, Int32($0.count)) }
  if count <= 0 { return [] }
  return ps.prefix(min(Int(count), capacity)).compactMap { process($0) }
}
func lidClosed() -> Bool? {
  let service = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("IOPMrootDomain"))
  guard service != 0 else { return nil }
  defer { IOObjectRelease(service) }
  return IORegistryEntryCreateCFProperty(
    service, "AppleClamshellState" as CFString, kCFAllocatorDefault, 0)?.takeRetainedValue()
    as? Bool
}
func isLocked() -> Bool {
  let d = CGSessionCopyCurrentDictionary() as? [String: Any]
  return d?["CGSSessionScreenIsLocked"] as? Bool == true
    || d?["kCGSessionOnConsoleKey"] as? Bool == false
}

final class Guard {
  private let record: URL
  private var paused = Set<Identity>()
  private var rejected = [Identity: String]()
  private var lidPort: IONotificationPortRef?
  private var lidWatch: io_object_t = 0
  private var sleeping = false
  private var closed = false
  private var locked = false
  private var lockNotice = false
  private var away = false
  private var timer: Timer?
  private var observers = [NSObjectProtocol]()
  private var signalSources = [DispatchSourceSignal]()
  private let accept: (Int32) -> Bool
  var onBlock: (Bool) -> Void = { _ in }
  var monitorNative = false
  var networkPermit: ((Bool) -> Bool)?
  private var signedClients = [Identity: String]()
  private func matches(_ items: [Running]) -> [Running] {
    let live = Set(items.map(\.key))
    rejected = rejected.filter { live.contains($0.key) }
    signedClients = signedClients.filter { live.contains($0.key) }
    var buffer = [CChar](repeating: 0, count: 4096)
    return items.filter { t in
      let k = t.key
      let n = proc_pidpath(k.pid, &buffer, UInt32(buffer.count))
      guard n > 0 else { return false }
      let path = String(cString: buffer)
      guard
        path.localizedCaseInsensitiveContains("claude")
          || path.localizedCaseInsensitiveContains("anthropic")
          || path.localizedCaseInsensitiveContains("aibo")
      else { return false }
      if !path.isEmpty {
        if rejected[k] == path { return false }
        if signedClients[k] == path { return true }
      }
      guard accept(k.pid) else {
        if !path.isEmpty { rejected[k] = path }
        signedClients.removeValue(forKey: k)
        return false
      }
      rejected.removeValue(forKey: k)
      signedClients[k] = path
      return true
    }
  }
  private(set) var blocked = false
  var pauseCount: Int { paused.count }
  init(at url: URL, verifier: @escaping (Int32) -> Bool = isAnthropicProcess) {
    record = url
    accept = verifier
    if let d = try? Data(contentsOf: url),
      let old = try? JSONDecoder().decode(Set<Identity>.self, from: d)
    {
      paused = Set(old.filter { process($0.pid)?.key == $0 && verifier($0.pid) })
    }
  }
  @discardableResult private func persist() -> Bool {
    do {
      try JSONEncoder().encode(paused).write(to: record, options: .atomic)
      return true
    } catch { return false }
  }
  // 保存进程号和启动时间，恢复时再次确认身份，避免唤醒被用户主动暂停的程序。
  func pause(_ candidates: [Running]) {
    let valid = Set(candidates.map(\.key))
    if networkPermit == nil { rejected = rejected.filter { valid.contains($0.key) } }
    var changed = false
    for k in paused where process(k.pid)?.key != k {
      paused.remove(k)
      changed = true
    }
    var first = [(Running, String)]()
    var rest = [(Running, String)]()
    var buffer = [CChar](repeating: 0, count: 4096)
    for t in candidates where !t.stopped {
      let n = proc_pidpath(t.key.pid, &buffer, UInt32(buffer.count))
      let path = n > 0 ? String(cString: buffer) : ""
      if !path.isEmpty && rejected[t.key] == path { continue }
      if path.localizedCaseInsensitiveContains("claude")
        || path.localizedCaseInsensitiveContains("anthropic")
      {
        first.append((t, path))
      } else {
        rest.append((t, path))
      }
    }
    for (t, path) in first + rest {
      let k = t.key
      guard accept(k.pid) else {
        rejected[k] = path
        continue
      }
      guard let fresh = process(k.pid), fresh.key == k, !fresh.stopped else { continue }
      if paused.insert(k).inserted && !persist() {
        paused.remove(k)
        continue
      }
      if kill(k.pid, SIGSTOP) != 0 {
        paused.remove(k)
        changed = true
      }
    }
    if changed { persist() }
  }
  func resume() {
    if networkPermit == nil { rejected.removeAll(keepingCapacity: false) }
    if paused.isEmpty { return }
    for k in paused {
      if let t = process(k.pid), t.key == k, t.stopped, accept(k.pid) {
        if kill(k.pid, SIGCONT) != 0 && errno != ESRCH { continue }
      }
      paused.remove(k)
    }
    persist()
  }
  // 锁屏、合盖和睡眠都会停止代理。只有显式开启保护后才暂停原生客户端。
  func update(lid: Bool? = nil, sleep: Bool? = nil, lock: Bool? = nil, tests: [Running]? = nil) {
    if let lid { closed = lid }
    if let sleep { sleeping = sleep }
    if let lock { locked = lock }
    let stop = closed || sleeping || locked || lockNotice || away
    if blocked != stop {
      blocked = stop
      onBlock(stop)
    }
    guard monitorNative else { return }
    if let permit = networkPermit {
      let targets = matches(tests ?? runningUsers())
      if stop || !permit(!targets.isEmpty) {
        pause(targets)
      } else {
        resume()
      }
    } else if stop {
      pause(tests ?? runningUsers())
    } else {
      resume()
    }
  }
  @discardableResult func watchLid() -> Bool {
    guard let port = IONotificationPortCreate(kIOMainPortDefault) else { return false }
    let service = IOServiceGetMatchingService(
      kIOMainPortDefault, IOServiceMatching("IOPMrootDomain"))
    guard service != 0 else {
      IONotificationPortDestroy(port)
      return false
    }
    defer { IOObjectRelease(service) }
    let callback: IOServiceInterestCallback = { context, _, _, _ in
      guard let context, let lid = lidClosed() else { return }
      let g = Unmanaged<Guard>.fromOpaque(context).takeUnretainedValue()
      if lid != g.closed { g.update(lid: lid, lock: isLocked()) }
    }
    guard
      IOServiceAddInterestNotification(
        port, service, kIOGeneralInterest, callback, Unmanaged.passUnretained(self).toOpaque(),
        &lidWatch) == KERN_SUCCESS
    else {
      IONotificationPortDestroy(port)
      return false
    }
    lidPort = port
    IONotificationPortSetDispatchQueue(port, DispatchQueue.main)
    return true
  }
  deinit {
    if lidWatch != 0 { IOObjectRelease(lidWatch) }
    if let port = lidPort { IONotificationPortDestroy(port) }
  }
  func start() {
    watchLid()
    let center = NSWorkspace.shared.notificationCenter
    let watch: (Notification.Name, @escaping () -> Void) -> Void = { n, f in
      self.observers.append(center.addObserver(forName: n, object: nil, queue: .main) { _ in f() })
    }
    watch(NSWorkspace.willSleepNotification) { self.update(sleep: true) }
    watch(NSWorkspace.didWakeNotification) {
      self.update(lid: lidClosed(), sleep: false, lock: isLocked())
    }
    watch(NSWorkspace.sessionDidResignActiveNotification) {
      self.away = true
      self.update(lock: true)
    }
    watch(NSWorkspace.sessionDidBecomeActiveNotification) {
      self.away = false
      self.update(lid: lidClosed(), lock: isLocked())
    }
    watch(NSWorkspace.didLaunchApplicationNotification) {
      if self.blocked || self.networkPermit != nil { self.update() }
    }
    let notices = DistributedNotificationCenter.default()
    for (s, state) in [("com.apple.screenIsLocked", true), ("com.apple.screenIsUnlocked", false)] {
      observers.append(
        notices.addObserver(forName: Notification.Name(s), object: nil, queue: .main) { _ in
          self.lockNotice = state
          self.update(lid: lidClosed(), lock: state || isLocked())
        })
    }
    for sig in [SIGTERM, SIGINT] {
      signal(sig, SIG_IGN)
      let src = DispatchSource.makeSignalSource(signal: sig, queue: .main)
      src.setEventHandler {
        self.onBlock(true)
        self.resume()
        exit(0)
      }
      src.resume()
      signalSources.append(src)
    }
    update(lid: lidClosed(), lock: isLocked())
    timer = Timer.scheduledTimer(withTimeInterval: 0.65, repeats: true) { _ in
      self.update(lid: lidClosed(), lock: isLocked())
    }
    timer?.tolerance = 0.08
  }
}
