import Foundation

// 丢弃休眠、换网或超时前发出的旧探测，防止把过期结果当成授权。
struct HealthGate {
  private var request: TimeInterval?
  private var allowUntil: TimeInterval = 0
  private var retryAt: TimeInterval = 0
  private var stale = false
  func valid(_ now: TimeInterval) -> Bool { now < allowUntil }
  mutating func invalidate(replace: Bool = false) {
    allowUntil = 0
    retryAt = 0
    if replace { request = nil }
    stale = (request != nil)
  }
  mutating func ask(_ now: TimeInterval) -> Bool {
    guard request == nil, now >= retryAt else { return false }
    request = now
    stale = false
    return true
  }
  mutating func reply(_ positive: Bool, at now: TimeInterval) {
    guard let start = request else { return }
    request = nil
    guard !stale, now >= start, now - start < 6 else {
      allowUntil = 0
      retryAt = 0
      return
    }
    allowUntil = positive ? now + 7 : 0
    retryAt = now + (positive ? 2.5 : 1.5)
  }
}
