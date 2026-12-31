import Foundation

@main struct Controls {
  static func main() throws {
    let url = FileManager.default.temporaryDirectory.appendingPathComponent(
      "routeguard-" + UUID().uuidString)
    defer { try? FileManager.default.removeItem(at: url) }
    precondition(Switches.load(url) == nil)
    var value = Switches(master: true, claude: true, other: true)
    try Data(#"{"master":true,"claude":true,"other":true}"#.utf8).write(to: url)
    precondition(Switches.load(url)?.mask == 3)
    for enabled: UInt8 in 0...7 {
      value.custom = enabled & 4 != 0
      value.claude = enabled & 1 != 0
      value.other = enabled & 2 != 0
      value.master = true
      try value.store(url)
      precondition(Switches.load(url)?.mask == enabled)
      value.master = false
      try value.store(url)
      var restored = Switches.load(url)!
      precondition(restored.mask == 0)
      restored.master = true
      precondition(restored.mask == enabled)
    }
    try Data("{}".utf8).write(to: url)
    precondition(Switches.load(url) == nil)
    var h = HealthGate()
    precondition(!h.valid(0) && h.ask(0))
    h.invalidate()
    h.reply(true, at: 1)
    precondition(!h.valid(1) && h.ask(2))
    h.reply(true, at: 3)
    precondition(h.valid(3) && !h.valid(11))
    print("通过：开关保存、恢复、失效状态和换网保护。")
  }
}
