import Foundation

/// AppKit displays LF paragraphs. The gradebook stores offsets into the exact
/// UTF-16 preview returned by the service, including any CRLF pairs.
package struct Passage {
  package let source: NSString
  package let display: String
  private let collapsed: [Int]

  package init(_ source: String) {
    self.source = source as NSString
    let units = Array(source.utf16)
    var shown: [UInt16] = []
    var breaks: [Int] = []
    var cursor = 0
    while cursor < units.count {
      if units[cursor] == 13 {
        shown.append(10)
        if cursor + 1 < units.count, units[cursor + 1] == 10 {
          cursor += 1
          breaks.append(cursor)
        }
      } else {
        shown.append(units[cursor])
      }
      cursor += 1
    }
    self.display = String(decoding: shown, as: UTF16.self)
    self.collapsed = breaks
  }

  private func offset(_ position: Int, toSource: Bool) -> Int {
    var low = 0
    var high = collapsed.count
    while low < high {
      let mid = (low + high) / 2
      let past = toSource ? collapsed[mid] - mid <= position : collapsed[mid] < position
      if past { low = mid + 1 } else { high = mid }
    }
    return toSource ? position + low : position - low
  }
  package func original(_ range: NSRange) -> (String, Int)? {
    guard range.location >= 0, range.length > 0,
      NSMaxRange(range) <= source.length - collapsed.count
    else { return nil }
    let start = offset(range.location, toSource: true)
    let end = offset(NSMaxRange(range), toSource: true)
    return (source.substring(with: NSRange(location: start, length: end - start)), start)
  }
  package func highlight(quote: String, at start: Int) -> NSRange? {
    let count = quote.utf16.count
    guard start >= 0, start <= source.length - count,
      source.substring(with: NSRange(location: start, length: count)) == quote
    else { return nil }
    let lower = offset(start, toSource: false)
    let upper = offset(start + count, toSource: false)
    return NSRange(location: lower, length: upper - lower)
  }
}
