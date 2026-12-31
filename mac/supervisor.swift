import AppKit
import Darwin
import Foundation
import Network

let appRoot = URL(fileURLWithPath: CommandLine.arguments[0]).resolvingSymlinksInPath()
  .deletingLastPathComponent()

final class PACProvider {
  // 单独响应 PAC 请求，避免菜单或签名检查阻塞系统读取规则。
  private let queue = DispatchQueue(label: "org.routeguard.pac")
  private var listener: NWListener?
  private let pac: Data
  private var connections = [UUID: NWConnection]()
  init(_ bytes: Data) { pac = bytes }
  func start() {
    let params = NWParameters.tcp
    params.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: 47870)
    params.requiredInterfaceType = .loopback
    do {
      let l = try NWListener(using: params)
      listener = l
      l.stateUpdateHandler = { [weak self, weak l] state in
        guard let self, self.listener === l else { return }
        if case .failed = state { self.retry() }
      }
      l.newConnectionHandler = { [weak self] conn in
        guard let self, self.connections.count < 40 else {
          conn.cancel()
          return
        }
        let id = UUID()
        self.connections[id] = conn
        conn.start(queue: self.queue)
        self.read(id, Data())
        self.queue.asyncAfter(deadline: .now() + 4) { [weak self] in self?.close(id) }
      }
      l.start(queue: queue)
    } catch { retry() }
  }
  private func retry() {
    listener?.cancel()
    listener = nil
    queue.asyncAfter(deadline: .now() + 2) { [weak self] in self?.start() }
  }
  private func close(_ id: UUID) { connections.removeValue(forKey: id)?.cancel() }
  private func read(_ id: UUID, _ prior: Data) {
    guard let c = connections[id] else { return }
    c.receive(minimumIncompleteLength: 1, maximumLength: 4096) { [weak self] data, _, end, err in
      guard let self, let c = self.connections[id] else { return }
      guard err == nil, let data, !data.isEmpty, !end, prior.count + data.count <= 8192 else {
        self.close(id)
        return
      }
      let req = prior + data
      guard req.range(of: Data([13, 10, 13, 10])) != nil else {
        self.read(id, req)
        return
      }
      let ok = req.starts(with: Data("GET /route.pac HTTP/1.".utf8))
      let code = ok ? "200 OK" : "404 Not Found"
      var result = Data(
        "HTTP/1.1 \(code)\r\nContent-Type: application/x-ns-proxy-autoconfig\r\nCache-Control: no-store\r\nConnection: close\r\nContent-Length: \(ok ? self.pac.count:0)\r\n\r\n"
          .utf8)
      if ok { result.append(self.pac) }
      c.send(content: result, completion: .contentProcessed { [weak self] _ in self?.close(id) })
    }
  }
}

final class RouteProcess {
  private var running: Process?
  private var control: Pipe?
  private var blocked = true
  private var restartAfter = Date.distantPast
  private var result: Pipe?
  private var health = HealthGate()
  private var reachable = false
  private var pathStamp = ""
  var changed: () -> Void = {}
  private(set) var mask: UInt8 = 0
  private(set) var accepted: UInt8?
  var installed: Bool { running?.isRunning == true && accepted == mask }
  var canConnect: Bool { installed && reachable && !blocked }
  var offline: Bool { blocked || !reachable }
  func apply(_ value: UInt8) {
    let prior = mask
    mask = value <= 7 ? value : 0
    if prior & 1 != mask & 1 { health.invalidate() }
    if prior != mask || !installed { sendPolicy() }
  }
  // 超过确认期限就关闭失联的子进程。新子进程从全部阻断开始。
  private func sendPolicy() {
    accepted = nil
    guard let pipe = control, running?.isRunning == true else { return }
    do { try pipe.fileHandleForWriting.write(contentsOf: Data([mask])) } catch {
      stop()
      return
    }
    let sent = mask
    DispatchQueue.main.asyncAfter(deadline: .now() + 1.8) { [weak self, weak pipe] in
      guard let self, let pipe, self.control === pipe, self.mask == sent, self.accepted != sent
      else { return }
      self.stop()
      self.changed()
    }
  }
  func permit(_ hasClients: Bool) -> Bool {
    guard hasClients else {
      health.invalidate()
      return false
    }
    guard mask & 1 != 0, canConnect, let request = control else {
      health.invalidate()
      return false
    }
    let now = ProcessInfo.processInfo.systemUptime
    if health.ask(now) {
      do { try request.fileHandleForWriting.write(contentsOf: Data([63])) } catch {
        health.invalidate()
        return false
      }
    }
    return health.valid(now)
  }
  private var timer: Timer?
  private var pathMonitor: NWPathMonitor?
  private var transport = Set<Int>()
  func restrict(_ flag: Bool) {
    blocked = flag
    if flag { stop() } else { ensure() }
  }
  func run() {
    timer = Timer.scheduledTimer(withTimeInterval: 1.5, repeats: true) { [weak self] _ in
      self?.ensure()
    }
    let mon = NWPathMonitor()
    pathMonitor = mon
    mon.pathUpdateHandler = { [weak self] path in
      guard let self else { return }
      let now = Set(path.availableInterfaces.filter { $0.name.hasPrefix("en") }.map { $0.index })
      let previous = self.reachable
      self.reachable = path.status == .satisfied && !now.isEmpty
      let stamp =
        String(describing: path.status) + String(path.supportsIPv4) + String(path.supportsIPv6)
        + String(describing: now.sorted())
      if self.pathStamp != stamp || !self.reachable { self.health.invalidate() }
      self.pathStamp = stamp
      if !self.transport.isEmpty && self.transport != now { self.stop() }
      self.transport = now
      self.ensure()
      if previous != self.reachable || !self.reachable { self.changed() }
    }
    mon.start(queue: .main)
  }
  private func stop() {
    accepted = nil
    health.invalidate(replace: true)
    result?.fileHandleForReading.readabilityHandler = nil
    result = nil
    try? control?.fileHandleForWriting.close()
    if let p = running, p.isRunning { p.terminate() }
    running = nil
    control = nil
  }
  private func ensure() {
    guard !blocked, lidClosed() != true, !isLocked() else {
      stop()
      return
    }
    if running?.isRunning == true || Date() < restartAfter { return }
    restartAfter = Date().addingTimeInterval(3)
    let p = Process()
    let pipe = Pipe()
    let replies = Pipe()
    accepted = nil
    health.invalidate(replace: true)
    result?.fileHandleForReading.readabilityHandler = nil
    result = replies
    replies.fileHandleForReading.readabilityHandler = { [weak self, weak p] fh in
      let data = fh.availableData
      if data.isEmpty { fh.readabilityHandler = nil }
      DispatchQueue.main.async { [weak self, weak p] in
        guard let self, let p, self.running === p else { return }
        if data.isEmpty {
          self.health.invalidate()
          self.accepted = nil
        }
        for byte in data {
          switch byte {
          case 65...72: self.accepted = byte - 65
          case 48, 49: self.health.reply(byte == 49, at: ProcessInfo.processInfo.systemUptime)
          default: self.stop()
          }
        }
        self.changed()
      }
    }
    p.executableURL = appRoot.appendingPathComponent("RouteGuardRelay")
    p.arguments = ["--serve"]
    p.standardInput = pipe
    p.standardOutput = replies
    p.standardError = FileHandle.nullDevice
    p.environment = [
      "HOME": NSHomeDirectory(), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "GOTRACEBACK": "none",
    ]
    do {
      try p.run()
      running = p
      control = pipe
      sendPolicy()
    } catch { stop() }
  }
}
