import AppKit
import GraderKit
import SwiftUI

/// A question offered before the conversation starts.
struct Suggestion: Identifiable {
  let title, detail, symbol, prompt: String
  var id: String { title }

  static func list(homework: Bool, course: Bool) -> [Suggestion] {
    if homework {
      return [
        Suggestion(
          title: "Student marks", detail: "Every student’s score in a table", symbol: "tablecells",
          prompt: "Show all student marks for this homework."),
        Suggestion(
          title: "Full marks", detail: "Who earned every point", symbol: "star",
          prompt: "Show the students who got full marks in this homework."),
        Suggestion(
          title: "Needs support", detail: "Scores below 60%", symbol: "lifepreserver",
          prompt: "Show the students who scored below 60% in this homework."),
        Suggestion(
          title: "Still to grade", detail: "Ungraded and partly graded work", symbol: "circle.dashed",
          prompt: "Show the students whose work in this homework is ungraded or only partly graded.")
      ]
    }
    if course {
      return [
        Suggestion(
          title: "Class marks", detail: "Every homework in one table", symbol: "tablecells",
          prompt: "Show all student marks for this class."),
        Suggestion(
          title: "Compare homework", detail: "Averages and where students struggled",
          symbol: "chart.bar", prompt: "Compare the average mark of each homework in this class."),
        Suggestion(
          title: "Class roster", detail: "Names, IDs, and email addresses", symbol: "person.3",
          prompt: "Show the roster for this class."),
        Suggestion(
          title: "Still to grade", detail: "Ungraded and partly graded work", symbol: "circle.dashed",
          prompt: "Show the ungraded or partly graded work in this class.")
      ]
    }
    return [
      Suggestion(
        title: "My classes", detail: "Classes and their homework", symbol: "books.vertical",
        prompt: "List my classes and the homework in each one."),
      Suggestion(
        title: "Still to grade", detail: "Unfinished work in every class", symbol: "circle.dashed",
        prompt: "Show the ungraded or partly graded work across all my classes."),
      Suggestion(
        title: "Draft a rubric", detail: "Plan criteria and points", symbol: "list.bullet.clipboard",
        prompt: "Help me draft a rubric for a new homework. Ask me what you need to know."),
      Suggestion(
        title: "Full marks", detail: "Top scores in every class", symbol: "star",
        prompt: "Show the students who got full marks across all my classes.")
    ]
  }
}

/// Fills the assistant window until the first message is sent.
struct AssistantIdleView: View {
  let homework: String?
  let course: String?
  let suggestions: [Suggestion]
  let send: (String) -> Void

  var body: some View {
    GeometryReader { geometry in
      ScrollView {
        VStack(spacing: 24) {
          Spacer(minLength: 0)
          hero
          Spacer(minLength: 0)
          LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 12), count: 2), spacing: 12) {
            ForEach(suggestions) { item in
              SuggestionCard(item: item) { send(item.prompt) }
            }
          }
        }
        .frame(maxWidth: assistantColumn)
        .padding(.horizontal, 20).padding(.vertical, 12)
        .frame(maxWidth: .infinity, minHeight: geometry.size.height)
      }
      .scrollBounceBehavior(.basedOnSize)
    }
  }

  private var hero: some View {
    VStack(spacing: 16) {
      Image(systemName: "sparkles")
        .font(.system(size: 34, weight: .medium))
        .foregroundStyle(.tint)
        .frame(width: 76, height: 76)
        .background(.tint.opacity(0.14), in: RoundedRectangle(cornerRadius: 22, style: .continuous))
        .accessibilityHidden(true)
      VStack(spacing: 6) {
        Text("What would you like to know?").font(.title.weight(.semibold))
        Text(subject).font(.title3).foregroundStyle(.secondary)
      }
      .multilineTextAlignment(.center)
    }
  }

  private var subject: String {
    let names = [homework, course].compactMap { $0 }.filter { !$0.isEmpty }
    return names.isEmpty ? "Ask about your classes, homework, and marks" : names.joined(separator: " · ")
  }
}

/// The widest the conversation and message field grow.
let assistantColumn: CGFloat = 820

private struct SuggestionCard: View {
  let item: Suggestion
  let action: () -> Void
  @State private var hovering = false

  var body: some View {
    Button(action: action) {
      VStack(alignment: .leading, spacing: 10) {
        Image(systemName: item.symbol).font(.title3).foregroundStyle(.tint).frame(height: 22)
        VStack(alignment: .leading, spacing: 2) {
          Text(item.title).font(.headline)
          Text(item.detail).font(.callout).foregroundStyle(.secondary).lineLimit(2)
        }
      }
      .frame(maxWidth: .infinity, minHeight: 76, alignment: .topLeading)
      .padding(14)
      .cardSurface(highlighted: hovering)
      .contentShape(Rectangle())
    }
    .buttonStyle(.plain)
    .onHover { hovering = $0 }
    .animation(.smooth(duration: 0.15), value: hovering)
  }
}

extension View {
  /// A quiet filled surface for content inside the conversation.
  func cardSurface(highlighted: Bool = false) -> some View {
    let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
    return background(.primary.opacity(highlighted ? 0.09 : 0.05), in: shape)
      .overlay(shape.strokeBorder(.primary.opacity(highlighted ? 0.16 : 0.08), lineWidth: 1))
  }

  /// A compact capsule for the menus in the message field.
  func pill() -> some View {
    font(.callout)
      .padding(.horizontal, 10).padding(.vertical, 5)
      .background(.primary.opacity(0.07), in: Capsule())
      .contentShape(Capsule())
  }

  /// Draws a menu as its pill label alone.
  func pillMenu() -> some View {
    menuStyle(.button).buttonStyle(.plain).menuIndicator(.hidden).fixedSize()
  }
}

/// The label of a pill menu. It is one text because assistive technologies treat each
/// view in a plain menu label as a separate control.
struct PillLabel: View {
  let title: String
  var symbol: String?
  var body: some View {
    let icon = symbol.map { Text("\(Image(systemName: $0))  ").foregroundStyle(.secondary) } ?? Text("")
    let chevron = Text("  \(Image(systemName: "chevron.down"))")
      .font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
    Text("\(icon)\(title)\(chevron)")
      .lineLimit(1)
      .accessibilityLabel(title)
      .pill()
  }
}

/// The instructor's message, aligned to the trailing edge.
struct UserBubble: View {
  let text: String
  var fileNames: [String] = []
  var body: some View {
    VStack(alignment: .leading, spacing: 6) {
      ForEach(fileNames.indices, id: \.self) { index in
        Label(fileNames[index], systemImage: "paperclip").font(.callout).lineLimit(1).truncationMode(.middle)
      }
      Text(text)
    }
      .font(.system(size: 14))
      .lineSpacing(2)
      .foregroundStyle(.white)
      .textSelection(.enabled)
      .padding(.horizontal, 14).padding(.vertical, 9)
      .background(Color.accentColor.gradient, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
      .frame(maxWidth: .infinity, alignment: .trailing)
      .padding(.leading, 80)
      .accessibilityLabel("You: \((fileNames + [text]).joined(separator: ", "))")
  }
}

/// Draws the Markdown of one message. Unchanged messages are not parsed again while another streams.
struct MarkdownText: View, Equatable {
  let source: String

  var body: some View {
    VStack(alignment: .leading, spacing: 10) {
      ForEach(MarkdownBlock.parse(source)) { block in
        content(block)
      }
    }
    .textSelection(.enabled)
  }

  @ViewBuilder private func content(_ block: MarkdownBlock) -> some View {
    switch block.kind {
    case .paragraph: Text(block.text).fixedSize(horizontal: false, vertical: true)
    case .heading(let level):
      Text(block.text).font(level == 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
    case .quote:
      Text(block.text).foregroundStyle(.secondary)
        .padding(.leading, 12)
        .overlay(alignment: .leading) { Capsule().fill(.tertiary).frame(width: 3) }
    case .item(let marker, let depth):
      HStack(alignment: .firstTextBaseline, spacing: 6) {
        Text(marker).foregroundStyle(.secondary).monospacedDigit()
          .frame(minWidth: 18, alignment: .trailing)
        Text(block.text).fixedSize(horizontal: false, vertical: true)
      }
      .padding(.leading, CGFloat(depth) * 20)
    case .code:
      ScrollView(.horizontal) {
        Text(block.text).font(.callout.monospaced()).padding(12)
      }
      .frame(maxWidth: .infinity, alignment: .leading)
      .cardSurface()
    case .table(let rows):
      ScrollView(.horizontal) { grid(rows).padding(12) }
        .frame(maxWidth: .infinity, alignment: .leading)
        .cardSurface()
    }
  }

  private func grid(_ rows: [[AttributedString]]) -> some View {
    Grid(alignment: .leading, horizontalSpacing: 20, verticalSpacing: 8) {
      ForEach(rows.indices, id: \.self) { row in
        GridRow {
          ForEach(rows[row].indices, id: \.self) { column in
            Text(rows[row][column])
              .fontWeight(row == 0 ? .semibold : .regular)
              .monospacedDigit()
          }
        }
        if row == 0 { Divider() }
      }
    }
  }
}

struct ToolCallCard: View {
  let call: ToolCall
  let showError: () -> Void

  var body: some View {
    if call.status == .failed {
      Button(action: showError) { card.contentShape(Rectangle()) }
        .buttonStyle(.plain)
        .help("Show tool error details")
        .accessibilityHint("Opens the error details for this tool")
    } else {
      card
    }
  }

  private var card: some View {
    HStack(spacing: 10) {
      Image(systemName: "wrench.and.screwdriver")
        .foregroundStyle(.secondary)
      Text(call.title).fontWeight(.medium)
      Spacer(minLength: 8)
      switch call.status {
      case .running:
        ProgressView().controlSize(.small)
        Text("Running").foregroundStyle(.secondary)
      case .succeeded:
        Label("Completed", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
      case .failed:
        Label("Failed", systemImage: "exclamationmark.circle.fill").foregroundStyle(.red)
        Image(systemName: "chevron.right")
          .font(.caption.weight(.semibold)).foregroundStyle(.secondary)
          .accessibilityHidden(true)
      case .interrupted:
        Label("Interrupted", systemImage: "pause.circle").foregroundStyle(.secondary)
      }
    }
    .font(.callout)
    .padding(.horizontal, 14).padding(.vertical, 10)
    .cardSurface()
    .accessibilityElement(children: .combine)
  }
}

/// Multi-line chat input where Return sends and Shift+Return inserts a newline.
struct ComposerTextView: View {
  @Binding var text: String
  let placeholder: String
  @Binding var isFocused: Bool
  let onSend: () -> Void
  @State private var height: CGFloat = 22

  var body: some View {
    ZStack(alignment: .topLeading) {
      if text.isEmpty {
        Text(placeholder)
          .font(.system(size: 15))
          .foregroundStyle(.tertiary)
          .allowsHitTesting(false)
      }
      ComposerTextFieldRepresentable(
        text: $text,
        isFocused: $isFocused,
        measuredHeight: $height,
        onSend: onSend
      )
      .frame(height: height)
    }
    .accessibilityLabel("Message")
  }
}

private struct ComposerTextFieldRepresentable: NSViewRepresentable {
  @Binding var text: String
  @Binding var isFocused: Bool
  @Binding var measuredHeight: CGFloat
  let onSend: () -> Void

  func makeCoordinator() -> Coordinator {
    Coordinator(parent: self)
  }

  func makeNSView(context: Context) -> NSScrollView {
    let scrollView = NSScrollView()
    scrollView.drawsBackground = false
    scrollView.borderType = .noBorder
    scrollView.hasHorizontalScroller = false
    scrollView.hasVerticalScroller = false
    scrollView.autohidesScrollers = true

    let textView = ComposerNSTextView()
    textView.delegate = context.coordinator
    textView.onFocusChange = { focused in
      DispatchQueue.main.async {
        if context.coordinator.parent.isFocused != focused {
          context.coordinator.parent.isFocused = focused
        }
      }
    }
    textView.onFrameChange = { [weak coordinator = context.coordinator] in
      coordinator?.updateHeight()
    }
    textView.isRichText = false
    textView.importsGraphics = false
    textView.allowsUndo = true
    textView.drawsBackground = false
    textView.font = .systemFont(ofSize: 15)
    textView.textColor = .labelColor
    textView.insertionPointColor = .controlAccentColor
    textView.isVerticallyResizable = true
    textView.isHorizontallyResizable = false
    textView.autoresizingMask = [.width]
    textView.textContainerInset = .zero
    textView.textContainer?.lineFragmentPadding = 0
    textView.textContainer?.widthTracksTextView = true
    textView.setAccessibilityLabel("Message")

    scrollView.documentView = textView
    context.coordinator.textView = textView
    context.coordinator.scrollView = scrollView
    return scrollView
  }

  func updateNSView(_ scrollView: NSScrollView, context: Context) {
    context.coordinator.parent = self
    guard let textView = context.coordinator.textView else { return }
    if !textView.hasMarkedText(), textView.string != text {
      textView.string = text
    }
    if isFocused, let window = textView.window, window.firstResponder !== textView {
      DispatchQueue.main.async {
        if let currentWindow = textView.window, currentWindow.firstResponder !== textView {
          currentWindow.makeFirstResponder(textView)
        }
      }
    }
    context.coordinator.updateHeight()
  }

  final class Coordinator: NSObject, NSTextViewDelegate {
    var parent: ComposerTextFieldRepresentable
    weak var textView: ComposerNSTextView?
    weak var scrollView: NSScrollView?

    init(parent: ComposerTextFieldRepresentable) {
      self.parent = parent
    }

    func textDidChange(_ notification: Notification) {
      guard let textView else { return }
      if parent.text != textView.string {
        parent.text = textView.string
      }
      updateHeight()
    }

    func textView(_ textView: NSTextView, doCommandBy commandSelector: Selector) -> Bool {
      if commandSelector == #selector(NSResponder.insertNewline(_:)) {
        if textView.hasMarkedText() {
          return false
        }
        let flags = NSApp.currentEvent?.modifierFlags.intersection(.deviceIndependentFlagsMask) ?? []
        if flags.contains(.shift) || flags.contains(.option) {
          textView.insertNewlineIgnoringFieldEditor(nil)
          textView.scrollRangeToVisible(textView.selectedRange())
          updateHeight()
          return true
        }
        parent.onSend()
        return true
      }
      return false
    }

    func updateHeight() {
      guard let textView, let container = textView.textContainer, let layout = textView.layoutManager else {
        return
      }
      layout.ensureLayout(for: container)
      let used = layout.usedRect(for: container).height
      let lineHeight = layout.defaultLineHeight(for: textView.font ?? .systemFont(ofSize: 15))
      let minHeight = max(22, ceil(lineHeight))
      let maxHeight = ceil(lineHeight * 8)
      let clamped = min(max(ceil(used), minHeight), maxHeight)
      scrollView?.hasVerticalScroller = used > maxHeight
      if abs(parent.measuredHeight - clamped) > 0.5 {
        DispatchQueue.main.async {
          self.parent.measuredHeight = clamped
        }
      }
    }
  }
}

private final class ComposerNSTextView: NSTextView {
  var onFocusChange: ((Bool) -> Void)?
  var onFrameChange: (() -> Void)?

  override func setFrameSize(_ newSize: NSSize) {
    let widthChanged = abs(frame.width - newSize.width) > 0.5
    super.setFrameSize(newSize)
    if widthChanged { onFrameChange?() }
  }

  override func becomeFirstResponder() -> Bool {
    let became = super.becomeFirstResponder()
    if became { onFocusChange?(true) }
    return became
  }

  override func resignFirstResponder() -> Bool {
    let resigned = super.resignFirstResponder()
    if resigned { onFocusChange?(false) }
    return resigned
  }
}
