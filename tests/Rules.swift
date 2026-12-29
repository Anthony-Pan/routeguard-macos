import Foundation
import JavaScriptCore

// 用独立的脚本环境测试已打包的 PAC，不连接任何浏览器或外部网站。
@main struct RuleTest {
  static func main() throws {
    let root = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
    let code = try String(
      contentsOf: root.appendingPathComponent("browser/route.pac"), encoding: .utf8)
    guard code.utf8.allSatisfy({ $0 < 128 }) else {
      print("Chrome 的内嵌 PAC 只能使用 ASCII 字符。")
      exit(2)
    }
    let raw = try Data(contentsOf: root.appendingPathComponent("browser/domains.json"))
    let zones = try JSONDecoder().decode([String].self, from: raw)
    guard zones.count == 39, Set(zones).count == zones.count, let ctx = JSContext() else { exit(2) }
    ctx.exceptionHandler = { _, _ in
      print("代理规则语法检查失败")
      exit(2)
    }
    ctx.evaluateScript(code)
    let find = ctx.objectForKeyedSubscript("FindProxyForURL")!
    func expect(_ name: String, _ decision: String) {
      let actual = find.call(withArguments: ["https://" + name + "/", name])?.toString()
      guard actual == decision else {
        print("规则不匹配", name)
        exit(2)
      }
    }
    for name in zones {
      for host in [name, name.uppercased() + ".", "a." + name, "a.b." + name] {
        expect(host, "PROXY 127.0.0.1:47871")
      }
      for other in ["not" + name, name + ".invalid"] { expect(other, "DIRECT") }
    }
    for local in ["localhost", "127.0.0.1", "example.org"] { expect(local, "DIRECT") }
    print("通过：156 个目标、78 个相似域名和 3 个未代理目标。")
  }
}
