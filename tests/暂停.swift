import Darwin
import Foundation

// 只把本次测试的两个子进程交给观察器，禁止枚举或发送信号给实际客户端。
@main struct PauseTest {
  enum Failure: Error { case 状态异常 }
  static func main() throws {
    if CommandLine.arguments.dropFirst().first == "--测试子进程" {
      Thread.sleep(forTimeInterval: 30)
      return
    }
    let a = Process()
    let b = Process()
    let record = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    defer {
      for child in [a, b] where child.isRunning {
        kill(child.processIdentifier, SIGCONT)
        child.terminate()
        child.waitUntilExit()
      }
      try? FileManager.default.removeItem(at: record)
    }
    for child in [a, b] {
      child.executableURL = URL(fileURLWithPath: CommandLine.arguments[0])
      child.arguments = ["--测试子进程"]
      try child.run()
    }
    let x = a.processIdentifier
    let y = b.processIdentifier
    let g = Guard(at: record, verifier: { $0 == x })
    var healthy = false
    var events = [Bool]()
    g.onBlock = { events.append($0) }
    g.networkPermit = { $0 && healthy }
    func check(_ paused: Bool, lid: Bool = false, lock: Bool = false, sleep: Bool = false) throws {
      let sample = [x, y].compactMap { process($0) }
      guard sample.count == 2 else { throw Failure.状态异常 }
      g.update(lid: lid, sleep: sleep, lock: lock, tests: sample)
      for _ in 0..<50 {
        if process(x)?.stopped == paused && process(y)?.stopped == false
          && g.blocked == (lid || lock || sleep)
        {
          return
        }
        usleep(10_000)
      }
      throw Failure.状态异常
    }
    try check(false)
    g.monitorNative = true
    try check(true)
    healthy = true
    try check(false)
    try check(true, lid: true)
    try check(true, lock: true)
    try check(true, sleep: true)
    healthy = false
    try check(true)
    healthy = true
    try check(false)
    guard events == [true, false], g.pauseCount == 0 else { throw Failure.状态异常 }
    print("通过：模拟断线、合盖、锁屏、睡眠和恢复，未暂停非目标进程。")
  }
}
