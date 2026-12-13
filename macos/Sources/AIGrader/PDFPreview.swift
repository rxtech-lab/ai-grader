import AppKit
import GraderKit
import PDFKit
import SwiftUI

/// One annotation drawn on a submission file, with the criterion it belongs to.
struct PlacedMark: Equatable {
  let question: Int
  let position: Int
  let mark: Mark
  /// Drawn during a live grading turn, before the score is recorded.
  let pending: Bool
  var deducts: Bool { (mark.deducted ?? 0) > 0 }
  var title: String {
    var text = "Q\(question + 1)"
    if let part = mark.part, !part.isEmpty { text += " · " + part }
    if let deducted = mark.deducted, deducted > 0 {
      text += " · −\(deducted.formatted()) \(deducted == 1 ? "pt" : "pts")"
    }
    return text + (pending ? " · drafting" : "")
  }
}

/// The hover card shown over a mark, matching the web viewer's tooltip.
struct MarkTip: View {
  let placed: PlacedMark
  var body: some View {
    VStack(alignment: .leading, spacing: 4) {
      Label(
        placed.title,
        systemImage: placed.deducts ? "minus.circle.fill" : "checkmark.circle.fill"
      )
      .font(.subheadline.weight(.semibold))
      .foregroundStyle(placed.deducts ? .orange : .green)
      if let note = placed.mark.note, !note.isEmpty {
        Text(note).font(.callout).fixedSize(horizontal: false, vertical: true)
      }
      if let quote = placed.mark.quote, !quote.isEmpty {
        Text("“\(quote)”").font(.caption).foregroundStyle(.secondary).lineLimit(4)
      }
    }
    .padding(12)
    .frame(width: 280, alignment: .leading)
  }
}

final class MarkPDFView: PDFView {
  var marking = false
  var callback: ((Int, Bounds?) -> Void)?
  var open: ((PlacedMark) -> Void)?
  var lastAnchor: UUID?
  var start: CGPoint?
  var selectionLayer = CAShapeLayer()
  var renderedData: Data?
  var renderedMarks: [PlacedMark] = []
  var overlays: [PDFAnnotation] = []
  private var hoverArea: NSTrackingArea?
  private var hovered: Int?
  private var popover: NSPopover?
  /// The mark under the cursor at mouse-down; it opens on mouse-up, after the click completes.
  private var pressedMark: Int?
  /// Hover popovers are child windows of this window. Showing one while a sheet is attached
  /// reorders the window's children and leaves the sheet hidden behind the dimmed window.
  private var presentingSheet: Bool { window?.attachedSheet != nil }

  override func keyDown(with event: NSEvent) {
    if marking && event.keyCode == 36, let page = currentPage, let document {
      present { $0.callback?(document.index(for: page) + 1, nil) }
    } else {
      super.keyDown(with: event)
    }
  }

  // MARK: Hover popovers

  private var sheetObserver: NSObjectProtocol?
  override func viewDidMoveToWindow() {
    super.viewDidMoveToWindow()
    if let sheetObserver { NotificationCenter.default.removeObserver(sheetObserver) }
    sheetObserver = nil
    guard let window else { return }
    // Sheets can also arrive from elsewhere, such as an instructor question during grading.
    sheetObserver = NotificationCenter.default.addObserver(
      forName: NSWindow.willBeginSheetNotification, object: window, queue: .main
    ) { [weak self] _ in
      MainActor.assumeIsolated {
        self?.popover?.animates = false
        self?.hover(nil)
      }
    }
  }
  deinit {
    if let sheetObserver { NotificationCenter.default.removeObserver(sheetObserver) }
  }

  override func updateTrackingAreas() {
    super.updateTrackingAreas()
    if let hoverArea { removeTrackingArea(hoverArea) }
    let area = NSTrackingArea(
      rect: .zero, options: [.mouseMoved, .mouseEnteredAndExited, .activeInActiveApp, .inVisibleRect],
      owner: self)
    addTrackingArea(area)
    hoverArea = area
  }
  override func mouseMoved(with event: NSEvent) {
    super.mouseMoved(with: event)
    guard start == nil else { return }
    guard !presentingSheet else {
      hover(nil)
      return
    }
    let index = overlayIndex(at: convert(event.locationInWindow, from: nil))
    hover(index)
    if index != nil && !marking { NSCursor.pointingHand.set() }
  }
  override func mouseExited(with event: NSEvent) {
    super.mouseExited(with: event)
    hover(nil)
  }
  override func scrollWheel(with event: NSEvent) {
    hover(nil)
    super.scrollWheel(with: event)
  }
  override func magnify(with event: NSEvent) {
    hover(nil)
    super.magnify(with: event)
  }
  private func overlayIndex(at point: CGPoint) -> Int? {
    guard let page = page(for: point, nearest: false) else { return nil }
    let local = convert(point, to: page)
    return overlays.lastIndex { $0.page === page && $0.bounds.insetBy(dx: -2, dy: -2).contains(local) }
  }
  func hover(_ index: Int?) {
    guard index != hovered else { return }
    hovered = index
    popover?.close()
    popover = nil
    guard let index, !presentingSheet, renderedMarks.indices.contains(index), let page = overlays[index].page else {
      return
    }
    let controller = NSHostingController(rootView: MarkTip(placed: renderedMarks[index]))
    controller.sizingOptions = .preferredContentSize
    let pop = NSPopover()
    pop.behavior = .applicationDefined
    pop.animates = true
    pop.contentViewController = controller
    let rect = convert(overlays[index].bounds, from: page).intersection(visibleRect)
    guard !rect.isNull, !rect.isEmpty else { return }
    pop.show(relativeTo: rect, of: self, preferredEdge: .maxY)
    popover = pop
  }

  // MARK: Marking and opening marks

  override func mouseDown(with event: NSEvent) {
    let point = convert(event.locationInWindow, from: nil)
    pressedMark = nil
    guard marking else {
      if let index = overlayIndex(at: point), renderedMarks.indices.contains(index) {
        hover(nil)
        pressedMark = index
        return
      }
      super.mouseDown(with: event)
      return
    }
    hover(nil)
    start = point
  }
  /// Closes any hover popover, then runs `action` after the current mouse event finishes so
  /// the sheet it presents attaches to a window with no popover or event tracking in flight.
  private func present(_ action: @escaping (MarkPDFView) -> Void) {
    popover?.animates = false
    hover(nil)
    DispatchQueue.main.async { [weak self] in
      if let self { action(self) }
    }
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
    if let index = pressedMark {
      pressedMark = nil
      let point = convert(event.locationInWindow, from: nil)
      if overlayIndex(at: point) == index, renderedMarks.indices.contains(index) {
        let placed = renderedMarks[index]
        present { $0.open?(placed) }
      }
      return
    }
    guard let origin = start else {
      super.mouseUp(with: event)
      return
    }
    start = nil
    selectionLayer.path = nil
    guard let page = page(for: origin, nearest: false), let doc = document else { return }
    let box = convert(page.bounds(for: .cropBox), from: page)
    let endPoint = convert(event.locationInWindow, from: nil)
    let rect = CGRect(
      x: min(origin.x, endPoint.x), y: min(origin.y, endPoint.y),
      width: abs(origin.x - endPoint.x), height: abs(origin.y - endPoint.y)
    ).intersection(box)
    guard rect.width > 1, rect.height > 1 else { return }
    let top = isFlipped ? rect.minY - box.minY : box.maxY - rect.maxY
    let pageNumber = doc.index(for: page) + 1
    let bounds = Bounds(
      left: (rect.minX - box.minX) / box.width, top: top / box.height,
      right: (rect.maxX - box.minX) / box.width, bottom: (top + rect.height) / box.height)
    present { $0.callback?(pageNumber, bounds) }
  }

  func render(_ marks: [PlacedMark]) {
    hover(nil)
    overlays.forEach { $0.page?.removeAnnotation($0) }
    overlays = []
    renderedMarks = []
    for placed in marks where placed.mark.textStart == nil {
      let mark = placed.mark
      guard mark.page > 0, let page = document?.page(at: mark.page - 1) else { continue }
      let bounds = mark.bounds ?? Bounds(left: 0.90, top: 0.02, right: 0.96, bottom: 0.08)
      let rect = bounds.pdfRect(crop: page.bounds(for: .cropBox), rotation: page.rotation)
      let annot = PDFAnnotation(
        bounds: rect, forType: mark.bounds == nil ? .text : .square, withProperties: nil)
      let tint: NSColor = placed.deducts ? .systemOrange : .systemGreen
      annot.contents = mark.note ?? mark.quote
      annot.color = tint.withAlphaComponent(0.85)
      annot.interiorColor = tint.withAlphaComponent(0.16)
      let border = PDFBorder()
      border.lineWidth = 2
      if placed.pending {
        border.style = .dashed
        border.dashPattern = [4, 3]
      }
      annot.border = border
      page.addAnnotation(annot)
      overlays.append(annot)
      renderedMarks.append(placed)
    }
  }
}

struct NativePDF: NSViewRepresentable {
  let data: Data, marks: [PlacedMark], marking: Bool
  let anchor: MarkSelection?
  let select: (Int, Bounds?) -> Void
  let open: (PlacedMark) -> Void
  func makeNSView(context: Context) -> MarkPDFView {
    let view = MarkPDFView()
    view.displayBox = .cropBox
    view.autoScales = true
    view.wantsLayer = true
    view.selectionLayer.fillColor = NSColor.selectedTextBackgroundColor.withAlphaComponent(0.5).cgColor
    view.layer?.addSublayer(view.selectionLayer)
    view.setAccessibilityLabel("Submission PDF")
    return view
  }
  func updateNSView(_ view: MarkPDFView, context: Context) {
    view.marking = marking
    view.callback = select
    view.open = open
    let changed = view.renderedData != data
    if changed {
      view.hover(nil)
      view.overlays = []
      view.document = PDFDocument(data: data)
      view.renderedData = data
    }
    if let anchor, anchor.id != view.lastAnchor, let page = view.document?.page(at: anchor.mark.page - 1) {
      view.lastAnchor = anchor.id
      if let bounds = anchor.mark.bounds {
        view.go(
          to: bounds.pdfRect(crop: page.bounds(for: .cropBox), rotation: page.rotation), on: page)
      } else {
        view.go(to: page)
      }
    }
    let visible = marks.filter { $0.mark.textStart == nil }
    guard changed || visible != view.renderedMarks else { return }
    InspectorScrollSample.measure(\.pdfMarks) { view.render(visible) }
  }
  static func dismantleNSView(_ view: MarkPDFView, coordinator: ()) { view.hover(nil) }
}
