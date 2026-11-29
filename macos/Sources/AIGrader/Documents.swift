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
  @ObservedObject var model: Workspace
  @State private var attemptID: Int?
  @State private var fileID: Int?
  @State private var passage = false
  @State private var marking = false
  @State private var selection: MarkSelection?
  @State private var data: Data?
  @State private var failure = ""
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
  var path: String {
    guard let f = file else { return "" }
    return model.activeRoute + "/files/\(f.id)"
      + (f.kind == "document" && !passage || f.kind == "pdf"
        ? "/pdf" : f.kind == "document" || f.kind == "text" ? "/text" : "")
  }
  private var previewRequest: String {
    [model.book, path, file?.key ?? "", String(model.review.session?.generation ?? 0)].joined(
      separator: "|")
  }
  var body: some View {
    preview
      .frame(maxWidth: .infinity, maxHeight: .infinity)
      .focusable().focused($viewerFocused)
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
      .task(id: previewRequest) { await loadFile() }
      .sheet(item: $selection) { MarkEditor(model: model, selection: $0) }
  }
  private var preview: some View {
    VStack(spacing: 0) {
      if let f = file {
        if attempts.count > 1 {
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
          }.padding(.horizontal, 8)
        } else if attempts.first?.late == true {
          Text("Late submission").font(.caption)
        }
        HStack {
          Picker("File", selection: Binding(get: { file?.id ?? -1 }, set: { fileID = $0 })) {
            ForEach(files) { Text($0.name).tag($0.id) }
          }.labelsHidden()
          if f.kind == "document" { Toggle("Passages", isOn: $passage).toggleStyle(.button) }
          if ["pdf", "document", "text"].contains(f.kind) {
            Toggle("Mark", isOn: $marking).toggleStyle(.button).accessibilityIdentifier(
              "mark-selection"
            ).disabled(model.review.current?.record == -1 || activeAttempt != latest)
          }
          if f.kind == "pdf" || f.kind == "document" {
            Button {
              export(f)
            } label: {
              Label("Save Annotated PDF…", systemImage: "square.and.arrow.down")
            }.labelStyle(.iconOnly)
          }
        }.padding(8)
        Divider()
        if !failure.isEmpty {
          ContentUnavailableView(
            "Preview Unavailable", systemImage: "doc.badge.ellipsis", description: Text(failure))
        } else if let data {
          if f.kind == "pdf" || (f.kind == "document" && !passage) {
            NativePDF(
              data: data, marks: marks(f), marking: marking, anchor: anchor,
              select: { page, bounds in
                var mark = Mark(file: f.key, page: page)
                mark.bounds = bounds
                begin(mark)
              })
          } else if f.kind == "text" || f.kind == "document" {
            NativeText(data: data, marks: marks(f), marking: marking, anchor: anchor) {
              quote, offset in
              var mark = Mark(file: f.key, page: 1)
              mark.quote = quote
              mark.textStart = offset
              begin(mark)
            }
          } else if let image = NSImage(data: data) {
            Image(nsImage: image).resizable().scaledToFit()
          } else {
            ContentUnavailableView("Preview Unavailable", systemImage: "doc")
          }
        } else {
          ProgressView().frame(maxHeight: .infinity)
        }
      } else {
        ContentUnavailableView(
          "No Submission Files", systemImage: "doc",
          description: Text(
            "Choose Submission Files in the Homework menu to import this homework’s hand-ins."))
      }
    }
  }
  private func loadFile() async {
    data = nil
    failure = ""
    marking = false
    guard let client = model.client, !path.isEmpty else { return }
    do {
      let bytes = try await client.bytes(
        path + "?homeworkGeneration=" + String(model.review.session?.generation ?? 0),
        generation: model.generation)
      try Task.checkCancellation()
      data = bytes
    } catch { if !Task.isCancelled { failure = error.localizedDescription } }
  }
  func marks(_ f: SubmissionFile) -> [Mark] {
    guard let r = model.review.current,
      activeAttempt == latest || related.filter({ $0.key == f.key }).count == 1
    else { return [] }
    var marks = model.review.grades(r).reduce(into: [Int: [Mark]]()) {
      $0[$1.index] = $1.annotations ?? []
    }
    if activeAttempt == latest, let job = model.review.jobs[r.queue], job.active {
      for (q, m) in job.drawings ?? [:] { if let i = Int(q) { marks[i] = m } }
    }
    return marks.values.flatMap { $0 }.filter { $0.file == f.key }
  }
  func begin(_ mark: Mark) {
    guard let key = model.key(model.focusCriterion ?? 0) else { return }
    selection = MarkSelection(key: key, mark: mark)
    marking = false
  }
  func export(_ f: SubmissionFile) {
    guard let student = model.review.selected, let client = model.client else { return }
    let route =
      model.activeRoute + "/files/\(f.id)/annotated?student=" + segment(student)
      + "&homeworkGeneration=" + String(model.review.session?.generation ?? 0)
    let gen = model.generation
    model.perform("Exporting PDF…") {
      guard let url = await choosePath(save: true, name: "Annotated.pdf") else { return }
      try await client.bytes(route, generation: gen).write(to: url, options: .atomic)
    }
  }
}

private final class MarkPDFView: PDFView {
  var marking = false
  var callback: ((Int, Bounds?) -> Void)?
  var lastAnchor: UUID?
  override func keyDown(with event: NSEvent) {
    if marking && event.keyCode == 36, let page = currentPage, let document {
      callback?(document.index(for: page) + 1, nil)
    } else {
      super.keyDown(with: event)
    }
  }
  var start: CGPoint?
  var selectionLayer = CAShapeLayer()
  var renderedData: Data?
  var renderedMarks: [Mark] = []
  var overlays: [PDFAnnotation] = []
  override func mouseDown(with event: NSEvent) {
    guard marking else {
      super.mouseDown(with: event)
      return
    }
    start = convert(event.locationInWindow, from: nil)
  }
  override func mouseDragged(with event: NSEvent) {
    guard let start else {
      super.mouseDragged(with: event)
      return
    }
    let point = convert(event.locationInWindow, from: nil)
    selectionLayer.path = CGPath(
      rect: CGRect(
        x: min(start.x, point.x), y: min(start.y, point.y), width: abs(start.x - point.x),
        height: abs(start.y - point.y)), transform: nil)
  }
  override func mouseUp(with event: NSEvent) {
    guard let a = start else {
      super.mouseUp(with: event)
      return
    }
    start = nil
    selectionLayer.path = nil
    guard let page = page(for: a, nearest: false), let doc = document else { return }
    let box = convert(page.bounds(for: .cropBox), from: page)
    let b = convert(event.locationInWindow, from: nil)
    let rect = CGRect(
      x: min(a.x, b.x), y: min(a.y, b.y), width: abs(a.x - b.x), height: abs(a.y - b.y)
    ).intersection(box)
    guard rect.width > 1, rect.height > 1 else { return }
    let top = isFlipped ? rect.minY - box.minY : box.maxY - rect.maxY
    callback?(
      doc.index(for: page) + 1,
      Bounds(
        left: (rect.minX - box.minX) / box.width, top: top / box.height,
        right: (rect.maxX - box.minX) / box.width, bottom: (top + rect.height) / box.height))
  }
}
private struct NativePDF: NSViewRepresentable {
  let data: Data, marks: [Mark], marking: Bool
  let anchor: MarkSelection?
  let select: (Int, Bounds?) -> Void
  func makeNSView(context: Context) -> MarkPDFView {
    let v = MarkPDFView()
    v.displayBox = .cropBox
    v.autoScales = true
    v.wantsLayer = true
    v.selectionLayer.fillColor = NSColor.selectedTextBackgroundColor.withAlphaComponent(0.5).cgColor
    v.layer?.addSublayer(v.selectionLayer)
    v.setAccessibilityLabel("Submission PDF")
    return v
  }
  func updateNSView(_ v: MarkPDFView, context: Context) {
    v.marking = marking
    v.callback = select
    let changed = v.renderedData != data
    if changed {
      v.document = PDFDocument(data: data)
      v.renderedData = data
    }
    if let anchor, anchor.id != v.lastAnchor, let page = v.document?.page(at: anchor.mark.page - 1)
    {
      v.lastAnchor = anchor.id
      if let bounds = anchor.mark.bounds {
        v.go(
          to: bounds.pdfRect(crop: page.bounds(for: .cropBox), rotation: page.rotation), on: page)
      } else {
        v.go(to: page)
      }
    }
    guard changed || marks != v.renderedMarks else { return }
    v.overlays.forEach { $0.page?.removeAnnotation($0) }
    v.overlays = []
    v.renderedMarks = marks
    for m in marks where m.textStart == nil {
      guard m.page > 0, let page = v.document?.page(at: m.page - 1) else { continue }
      let bounds = m.bounds ?? Bounds(left: 0.90, top: 0.02, right: 0.96, bottom: 0.08)
      let rect = bounds.pdfRect(crop: page.bounds(for: .cropBox), rotation: page.rotation)
      let annot = PDFAnnotation(
        bounds: rect, forType: m.bounds == nil ? .text : .square, withProperties: nil)
      annot.contents = m.note ?? m.quote
      annot.color = .systemOrange
      annot.interiorColor = NSColor.systemYellow.withAlphaComponent(0.25)
      page.addAnnotation(annot)
      v.overlays.append(annot)
    }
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
    let t = PassageView()
    t.setAccessibilityIdentifier("submission-passage")
    t.setAccessibilityLabel("Submission passage")
    t.isEditable = false
    t.isSelectable = true
    t.isVerticallyResizable = true
    t.autoresizingMask = [.width]
    t.textContainer?.widthTracksTextView = true
    t.font = .systemFont(ofSize: 15)
    t.textContainerInset = NSSize(width: 14, height: 12)
    scroll.hasVerticalScroller = true
    scroll.documentView = t
    return scroll
  }
  func updateNSView(_ scroll: NSScrollView, context: Context) {
    guard let t = scroll.documentView as? PassageView else { return }
    if t.sourceData != data {
      t.sourceData = data
      t.passage = Passage(String(decoding: data, as: UTF8.self))
      t.string = t.passage.display
    }
    t.marking = marking
    if let anchor, anchor.id != t.lastAnchor, let start = anchor.mark.textStart,
      let quote = anchor.mark.quote,
      let range = t.passage.highlight(quote: quote, at: start)
    {
      t.lastAnchor = anchor.id
      t.setSelectedRange(range)
      t.scrollRangeToVisible(range)
    }
    t.callback = select
    t.layoutManager?.removeTemporaryAttribute(
      .backgroundColor,
      forCharacterRange: NSRange(location: 0, length: (t.string as NSString).length))
    for m in marks {
      if let offset = m.textStart, let quote = m.quote,
        let range = t.passage.highlight(quote: quote, at: offset)
      {
        t.layoutManager?.addTemporaryAttribute(
          .backgroundColor, value: NSColor.systemYellow.withAlphaComponent(0.4),
          forCharacterRange: range)
      }
    }
  }
}
