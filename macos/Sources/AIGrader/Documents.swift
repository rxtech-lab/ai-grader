import AppKit
import GraderKit
import PDFKit
import SwiftUI

struct MarkSelection: Identifiable {
  let id = UUID()
  let key: EditKey
  let mark: Mark
  var position: Int = -1
}
struct SubmissionView: View {
  private struct PreviewRequest: Equatable {
    enum Format: String {
      case pdf = "/pdf"
      case text = "/text"
      case original = ""
    }

    let book: String
    let generation: String
    let homeworkGeneration: Int
    let route: String
    let file: SubmissionFile
    let format: Format
    var path: String { route + "/files/\(file.id)" + format.rawValue }
  }

  @ObservedObject var model: Workspace
  @State private var attemptID: Int?
  @State private var fileID: Int?
  @State private var passage = false
  @State private var marking = false
  @State private var selection: MarkSelection?
  @State private var loadedPreview: (request: PreviewRequest, result: Result<Data, Error>)?
  @FocusState private var viewerFocused: Bool
  var anchor: MarkSelection? {
    guard let anchor = model.documentMark, anchor.key.book == model.book,
      anchor.key.route == model.activeRoute,
      anchor.key.row == model.review.selected, anchor.mark.file == file?.key
    else { return nil }
    return anchor
  }
  var latest: Int { model.review.current?.submission ?? -1 }
  var attempts: [SubmissionAttempt] {
    model.review.session?.submissions?.first { $0.index == latest }?.attempts ?? []
  }
  var activeAttempt: Int { attempts.first { $0.index == attemptID }?.index ?? latest }
  var related: [SubmissionFile] {
    let ids = Set(attempts.map(\.index) + [latest])
    return model.review.session?.files.filter { ids.contains($0.submission) } ?? []
  }
  var files: [SubmissionFile] { related.filter { $0.submission == activeAttempt } }
  var file: SubmissionFile? { files.first(where: { $0.id == fileID }) ?? files.first }
  private var previewRequest: PreviewRequest? {
    guard let file else { return nil }
    let format: PreviewRequest.Format
    switch file.kind {
    case "pdf": format = .pdf
    case "document": format = passage ? .text : .pdf
    case "text": format = .text
    default: format = .original
    }
    return PreviewRequest(
      book: model.book, generation: model.generation,
      homeworkGeneration: model.review.session?.generation ?? 0,
      route: model.activeRoute, file: file, format: format)
  }
  var body: some View {
    let request = previewRequest
    preview(request)
      .frame(maxWidth: .infinity, maxHeight: .infinity)
      .onChange(of: model.focusRevision) { _, _ in
        if model.focusCriterion == nil { viewerFocused = true }
      }
      .onChange(of: model.review.selected) { _, _ in
        attemptID = nil
        fileID = nil
      }
      .onChange(of: model.documentMark?.id) { _, _ in
        guard let location = model.documentMark else { return }
        let matches = related.filter { $0.key == location.mark.file }
        guard
          let target = matches.first(where: { $0.submission == latest })
            ?? (matches.count == 1 ? matches.first : nil)
        else { return }
        attemptID = target.submission
        fileID = target.id
        passage = location.mark.textStart != nil
      }
      .task(id: request) { await loadFile(request) }
      .sheet(item: $selection) { MarkEditor(model: model, selection: $0) }
  }
  private func preview(_ request: PreviewRequest?) -> some View {
    ZStack {
      Color(nsColor: .underPageBackgroundColor).ignoresSafeArea()
      if let request {
        document(request)
          .safeAreaPadding(.top, 64)
      } else {
        ContentUnavailableView(
          "No Submission Files", systemImage: "doc.on.doc",
          description: Text(
            "Choose Submission Files in the Homework menu to import this homework’s hand-ins."))
      }
    }
    .focusable()
    .focused($viewerFocused)
    .focusEffectDisabled()
    .overlay(alignment: .top) {
      if let request {
        controlBar(request.file)
          .padding(.top, 12)
          .padding(.horizontal, 16)
      }
    }
  }
  @ViewBuilder private func document(_ request: PreviewRequest) -> some View {
    // Selection changes before the new load task runs. The old response may be a different format.
    let result = loadedPreview?.request == request ? loadedPreview?.result : nil
    let shown = request.file
    switch result {
    case .failure(let error):
      ContentUnavailableView(
        "Preview Unavailable", systemImage: "doc.badge.ellipsis",
        description: Text(error.localizedDescription))
    case .success(let data):
      switch request.format {
      case .pdf:
        NativePDF(
          data: data, marks: marks(shown), marking: marking, anchor: anchor,
          select: { page, bounds in
            var mark = Mark(file: shown.key, page: page)
            mark.bounds = bounds
            begin(mark)
          },
          open: edit)
      case .text:
        NativeText(data: data, marks: marks(shown).map(\.mark), marking: marking, anchor: anchor) { quote, offset in
          var mark = Mark(file: shown.key, page: 1)
          mark.quote = quote
          mark.textStart = offset
          begin(mark)
        }
      case .original:
        if let image = NSImage(data: data) {
          ScrollView([.horizontal, .vertical]) {
            Image(nsImage: image).resizable().scaledToFit().padding(24)
              .shadow(color: .black.opacity(0.15), radius: 10, y: 4)
          }
        } else {
          ContentUnavailableView("Preview Unavailable", systemImage: "doc")
        }
      }
    case nil:
      ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
    }
  }
  private func symbol(_ kind: String) -> String {
    switch kind {
    case "pdf": return "doc.richtext"
    case "document": return "doc.text"
    case "text": return "text.alignleft"
    case "image": return "photo"
    default: return "doc"
    }
  }
  private func controlBar(_ shown: SubmissionFile) -> some View {
    GlassGroup(spacing: 10) {
      HStack(spacing: 10) {
        filePicker(shown)
        Spacer(minLength: 0)
        tools(shown)
      }
    }
  }
  private func filePicker(_ shown: SubmissionFile) -> some View {
    HStack(spacing: 8) {
      Image(systemName: symbol(shown.kind)).foregroundStyle(.secondary)
      Picker("File", selection: Binding(get: { file?.id ?? -1 }, set: { fileID = $0 })) {
        ForEach(files) { Text($0.name).tag($0.id) }
      }
      .labelsHidden()
      .pickerStyle(.menu)
      .buttonStyle(.borderless)
      .fixedSize()
      if attempts.count > 1 {
        Divider().frame(height: 16)
        Picker(
          "Submission attempt",
          selection: Binding(
            get: { activeAttempt },
            set: {
              attemptID = $0
              fileID = nil
              marking = false
            })
        ) {
          ForEach(attempts) { Text($0.label(latest: latest)).tag($0.index) }
        }
        .labelsHidden()
        .pickerStyle(.menu)
        .buttonStyle(.borderless)
        .fixedSize()
      } else if attempts.first?.late == true {
        Text("Late")
          .font(.caption.weight(.semibold))
          .padding(.horizontal, 7).padding(.vertical, 2)
          .background(.orange.opacity(0.18), in: Capsule())
          .foregroundStyle(.orange)
          .accessibilityLabel("Late submission")
      }
    }
    .padding(.horizontal, 14).padding(.vertical, 7)
    .glassCapsule()
  }
  private func tools(_ shown: SubmissionFile) -> some View {
    HStack(spacing: 4) {
      if shown.kind == "document" {
        Toggle(isOn: $passage) {
          Label("Passages", systemImage: "text.quote")
        }
        .help("Show the document as selectable passages")
      }
      if ["pdf", "document", "text"].contains(shown.kind) {
        Toggle(isOn: $marking) {
          Label("Mark", systemImage: "highlighter")
        }
        .help(
          marking
            ? "Drag on the page or select text to annotate"
            : "Add an annotation to the submission"
        )
        .accessibilityIdentifier("mark-selection")
        .disabled(model.review.current?.record == -1 || activeAttempt != latest)
      }
      if shown.kind == "pdf" || shown.kind == "document" {
        Button {
          export(shown)
        } label: {
          Label("Save Annotated PDF…", systemImage: "square.and.arrow.down")
        }
        .help("Save Annotated PDF…")
      }
    }
    .toggleStyle(.button)
    .buttonStyle(.borderless)
    .labelStyle(.iconOnly)
    .imageScale(.large)
    .padding(.horizontal, 10).padding(.vertical, 6)
    .glassCapsule(tint: marking ? .accentColor : nil)
  }
  private func loadFile(_ request: PreviewRequest?) async {
    guard !Task.isCancelled, request == previewRequest else { return }
    loadedPreview = nil
    marking = false
    guard let request, let client = model.client else { return }
    do {
      let bytes = try await client.bytes(
        request.path + "?homeworkGeneration=" + String(request.homeworkGeneration),
        generation: request.generation)
      guard !Task.isCancelled, request == previewRequest else { return }
      loadedPreview = (request, .success(bytes))
    } catch {
      guard !Task.isCancelled, request == previewRequest else { return }
      loadedPreview = (request, .failure(error))
    }
  }
}

extension SubmissionView {
  func begin(_ mark: Mark) {
    guard let key = model.key(model.focusCriterion ?? 0) else { return }
    selection = MarkSelection(key: key, mark: mark)
    marking = false
  }
  func export(_ shown: SubmissionFile) {
    guard let student = model.review.selected, let client = model.client else { return }
    let route =
      model.activeRoute + "/files/\(shown.id)/annotated?student=" + segment(student)
      + "&homeworkGeneration=" + String(model.review.session?.generation ?? 0)
    let gen = model.generation
    model.perform("Exporting PDF…") {
      guard let url = await choosePath(save: true, name: "Annotated.pdf") else { return }
      try await client.bytes(route, generation: gen).write(to: url, options: .atomic)
    }
  }
}

extension SubmissionView {
  func marks(_ shown: SubmissionFile) -> [PlacedMark] {
    guard let row = model.review.current,
      activeAttempt == latest || related.filter({ $0.key == shown.key }).count == 1
    else { return [] }
    var drawn: [Int: [Mark]] = [:]
    if activeAttempt == latest, let job = model.review.jobs[row.queue], job.active {
      for (key, list) in job.drawings ?? [:] { if let index = Int(key) { drawn[index] = list } }
    }
    var result: [PlacedMark] = []
    for index in drawn.keys.sorted() {
      for (position, mark) in (drawn[index] ?? []).enumerated() where mark.file == shown.key {
        result.append(PlacedMark(question: index, position: position, mark: mark, pending: true))
      }
    }
    for grade in model.review.grades(row) where drawn[grade.index] == nil {
      for (position, mark) in (grade.annotations ?? []).enumerated() where mark.file == shown.key {
        result.append(
          PlacedMark(question: grade.index, position: position, mark: mark, pending: false))
      }
    }
    return result
  }
  /// Opens a saved mark for editing, as clicking a mark does in the web viewer.
  func edit(_ placed: PlacedMark) {
    guard !placed.pending, activeAttempt == latest, model.review.current?.record ?? -1 >= 0,
      let key = model.key(placed.question)
    else { return }
    selection = MarkSelection(key: key, mark: placed.mark, position: placed.position)
  }
}

private final class PassageView: NSTextView {
  var lastAnchor: UUID?
  var marking = false
  var sourceData: Data?
  var passage = Passage("")
  var callback: ((String, Int) -> Void)?
  override func mouseUp(with event: NSEvent) {
    super.mouseUp(with: event)
    if marking { markSelection() }
  }
  override func keyDown(with event: NSEvent) {
    if marking && event.keyCode == 36 { markSelection() } else { super.keyDown(with: event) }
  }
  func markSelection() {
    if let (quote, offset) = passage.original(selectedRange()) { callback?(quote, offset) }
  }
}
private struct NativeText: NSViewRepresentable {
  let data: Data, marks: [Mark], marking: Bool
  let anchor: MarkSelection?
  let select: (String, Int) -> Void
  func makeNSView(context: Context) -> NSScrollView {
    let scroll = NSScrollView()
    let textView = PassageView()
    textView.setAccessibilityIdentifier("submission-passage")
    textView.setAccessibilityLabel("Submission passage")
    textView.isEditable = false
    textView.isSelectable = true
    textView.isVerticallyResizable = true
    textView.autoresizingMask = [.width]
    textView.textContainer?.widthTracksTextView = true
    textView.font = .systemFont(ofSize: 15)
    textView.textContainerInset = NSSize(width: 14, height: 12)
    scroll.hasVerticalScroller = true
    scroll.documentView = textView
    return scroll
  }
  func updateNSView(_ scroll: NSScrollView, context: Context) {
    guard let textView = scroll.documentView as? PassageView else { return }
    if textView.sourceData != data {
      textView.sourceData = data
      // Lossy decoding keeps a readable passage even when a hand-in has invalid UTF-8.
      // swiftlint:disable:next optional_data_string_conversion
      textView.passage = Passage(String(decoding: data, as: UTF8.self))
      textView.string = textView.passage.display
    }
    textView.marking = marking
    if let anchor, anchor.id != textView.lastAnchor, let start = anchor.mark.textStart,
      let quote = anchor.mark.quote,
      let range = textView.passage.highlight(quote: quote, at: start) {
      textView.lastAnchor = anchor.id
      textView.setSelectedRange(range)
      textView.scrollRangeToVisible(range)
    }
    textView.callback = select
    textView.layoutManager?.removeTemporaryAttribute(
      .backgroundColor,
      forCharacterRange: NSRange(location: 0, length: (textView.string as NSString).length))
    for mark in marks {
      if let offset = mark.textStart, let quote = mark.quote,
        let range = textView.passage.highlight(quote: quote, at: offset) {
        textView.layoutManager?.addTemporaryAttribute(
          .backgroundColor, value: NSColor.systemYellow.withAlphaComponent(0.4),
          forCharacterRange: range)
      }
    }
  }
}
