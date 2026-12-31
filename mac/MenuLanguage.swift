import Foundation

// The launch agent is a standalone executable, without an app bundle.
// Keep the menu strings independent from the relay's state and wire format.
struct MenuLanguage {
  private let chinese: Bool

  init(_ code: String?) {
    chinese = code?.lowercased().split(whereSeparator: { $0 == "-" || $0 == "_" }).first == "zh"
  }

  func callAsFunction(_ zh: String, _ en: String) -> String {
    chinese ? zh : en
  }

  func ruleCount(_ n: Int) -> String {
    self("\(n) 条规则，包含子域名", "\(n) \(n == 1 ? "rule" : "rules"), including subdomains")
  }

  func summary(_ mask: UInt8, custom: Bool) -> String {
    func state(_ bit: UInt8) -> String {
      mask & bit != 0 ? self("开", "on") : self("关", "off")
    }
    var parts = ["Claude " + state(1), self("Google 和 OpenAI ", "Google & OpenAI ") + state(2)]
    if custom { parts.append(self("自定义 ", "Custom ") + state(4)) }
    return parts.joined(separator: " · ")
  }
}

let menuText = MenuLanguage(Locale.preferredLanguages.first)
