import Foundation

/// One block of an assistant reply. Foundation parses the Markdown, and this
/// groups the result into blocks because `Text` only draws inline styles.
package struct MarkdownBlock: Identifiable {
  package enum Kind: Equatable {
    case paragraph, code, quote
    case heading(Int)
    /// The marker is empty for later paragraphs of the same item.
    case item(marker: String, depth: Int)
    /// The first row holds the column headings.
    case table([[AttributedString]])
  }
  package let id: Int
  package var kind: Kind
  package var text = AttributedString()

  package static func parse(_ source: String) -> [MarkdownBlock] {
    let options = AttributedString.MarkdownParsingOptions(
      interpretedSyntax: .full, failurePolicy: .returnPartiallyParsedIfPossible)
    guard let parsed = try? AttributedString(markdown: source, options: options) else {
      return [MarkdownBlock(id: 0, kind: .paragraph, text: AttributedString(source))]
    }
    var blocks: [MarkdownBlock] = []
    var current: Int?
    var listItem: Int?
    for (intent, range) in parsed.runs[\.presentationIntent] {
      var text = AttributedString(parsed[range])
      text.presentationIntent = nil
      // Components run from the innermost block outward.
      let components = intent?.components ?? []
      if let table = components.first(where: { $0.isTable }) {
        if table.identity != current { blocks.append(MarkdownBlock(id: blocks.count, kind: .table([]))) }
        current = table.identity
        blocks[blocks.count - 1].add(cell: text, at: components)
        continue
      }
      let identity = components.first?.identity
      if let identity, identity == current {
        blocks[blocks.count - 1].text += text
        continue
      }
      current = identity
      let item = components.first { $0.isListItem }?.identity
      blocks.append(
        MarkdownBlock(
          id: blocks.count, kind: kind(components, continuing: item != nil && item == listItem),
          text: text))
      listItem = item
      if blocks[blocks.count - 1].kind == .code { blocks[blocks.count - 1].trimNewline() }
    }
    return blocks
  }

  private static func kind(
    _ components: [PresentationIntent.IntentType], continuing: Bool
  ) -> Kind {
    for component in components {
      switch component.kind {
      case .codeBlock: return .code
      case .header(let level): return .heading(level)
      case .blockQuote: return .quote
      case .listItem(let ordinal):
        let lists = components.filter { $0.kind == .orderedList || $0.kind == .unorderedList }
        let marker = lists.first?.kind == .orderedList ? "\(ordinal)." : "•"
        return .item(marker: continuing ? "" : marker, depth: lists.count - 1)
      default: continue
      }
    }
    return .paragraph
  }

  private mutating func add(cell: AttributedString, at components: [PresentationIntent.IntentType]) {
    guard case .table(var rows) = kind else { return }
    var row = 0
    var column = 0
    for component in components {
      switch component.kind {
      case .tableCell(let index): column = index
      case .tableRow(let index): row = index
      default: continue
      }
    }
    // Foundation omits empty cells, so pad to the reported position.
    while rows.count <= row { rows.append([]) }
    while rows[row].count <= column { rows[row].append(AttributedString()) }
    rows[row][column] += cell
    kind = .table(rows)
  }

  private mutating func trimNewline() {
    if text.characters.last == "\n" { text.characters.removeLast() }
  }
}

extension PresentationIntent.IntentType {
  fileprivate var isTable: Bool {
    if case .table = kind { return true }
    return false
  }
  fileprivate var isListItem: Bool {
    if case .listItem = kind { return true }
    return false
  }
}
