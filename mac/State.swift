import Foundation

struct Switches: Codable, Equatable {
  var master: Bool
  var claude: Bool
  var other: Bool
  var mask: UInt8 { master ? ((claude ? 1 : 0) | (other ? 2 : 0)) : 0 }
  static var closed: Self { Self(master: false, claude: false, other: false) }
  static func load(_ path: URL) -> Self? {
    guard let data = try? Data(contentsOf: path), data.count < 512 else { return nil }
    return try? JSONDecoder().decode(Self.self, from: data)
  }
  func store(_ path: URL) throws {
    try JSONEncoder().encode(self).write(to: path, options: .atomic)
    guard Self.load(path) == self else { throw CocoaError(.fileWriteUnknown) }
  }
}
