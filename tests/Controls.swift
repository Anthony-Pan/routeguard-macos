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
    for id in ["zh-Hans-CN", "zh_TW", "ZH", "zh-Hant"] {
      let language = MenuLanguage(id)
      precondition(language.summary(5, custom: true) == "Claude 开 · Google 和 OpenAI 关 · 自定义 开")
      precondition(language.ruleCount(2) == "2 条规则，包含子域名")
    }
    for id in ["en-GB", "en_US", "ja", nil, "zhx"] {
      let language = MenuLanguage(id)
      precondition(language.summary(2, custom: false) == "Claude off · Google & OpenAI on")
      precondition(language.ruleCount(1) == "1 rule, including subdomains")
      precondition(language.ruleCount(64) == "64 rules, including subdomains")
    }
    print("通过：开关保存、恢复、失效状态、换网保护和中英文菜单。")
  }
}
