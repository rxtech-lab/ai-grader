import AppKit
import GraderKit
import SwiftUI

enum InspectorScrollLog {
  #if DEBUG
    static let enabled = true
  #else
    static let enabled = Bundle.main.object(forInfoDictionaryKey: "GraderBuildChannel") as? String == "development"
      || CommandLine.arguments.contains("--debug-inspector-scroll")
  #endif

  private static let output = DispatchQueue(label: "io.rxlab.ai-grader.inspector-scroll", qos: .utility)
  private static let file: URL = {
    let root: URL
    if let directory = ServiceLaunchOptions(arguments: CommandLine.arguments).directory {
      root = URL(fileURLWithPath: directory).appendingPathComponent("Logs", isDirectory: true)
    } else {
      root = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0]
        .appendingPathComponent("Logs/AI Grader", isDirectory: true)
    }
    return root.appendingPathComponent("inspector-scroll.log")
  }()

  static func write(_ message: String) {
    let date = Date()
    let uptime = CACurrentMediaTime()
    output.async {
      let time = date.ISO8601Format(.init(includingFractionalSeconds: true))
      let prefix = "[inspector-scroll] time=\(time) pid=\(ProcessInfo.processInfo.processIdentifier)"
      let line = Data("\(prefix) t=\(String(format: "%.3f", uptime)) \(message)\n".utf8)
      try? FileHandle.standardError.write(contentsOf: line)
      do { try append(line) } catch { NSLog("[inspector-scroll] Could not save trace: %@", error.localizedDescription) }
    }
  }

  private static func append(_ line: Data) throws {
    let directory = file.deletingLastPathComponent()
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                            attributes: [.posixPermissions: 0o700])
    var info = stat()
    if stat(file.path, &info) == 0, info.st_size >= 1_048_576 {
      if rename(file.path, file.appendingPathExtension("1").path) != 0 && errno != ENOENT {
        throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
      }
    }
    let descriptor = open(file.path, O_WRONLY | O_APPEND | O_CREAT | O_CLOEXEC, 0o600)
    guard descriptor >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
    let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
    try handle.write(contentsOf: line)
    try handle.close()
  }
}

/// One burst of wheel input or viewport movement in the Grades or Activity scroll view.
@MainActor
final class InspectorScrollSample {
  static weak var active: InspectorScrollSample?

  struct Timing {
    var calls = 0
    var maxMs = 0.0
    var description: String { "\(calls)/\(String(format: "%.1f", maxMs))" }
  }
  var gradeLookup = Timing(), reviewEvent = Timing(), pdfMarks = Timing()
  var inspectorBodies = 0, questionBodies = 0, markBodies = 0, activityBodies = 0
  var wheelEvents = 0, offsetChanges = 0
  var maxInputDelay: TimeInterval?
  var maxMainGap: TimeInterval = 0
  let start: TimeInterval
  var lastMovement: TimeInterval
  var lastTick: TimeInterval

  init(at time: TimeInterval) {
    start = time
    lastMovement = time
    lastTick = time
  }

  static func measure<T>(_ metric: ReferenceWritableKeyPath<InspectorScrollSample, Timing>, _ work: () -> T) -> T {
    guard let active else { return work() }
    let start = CACurrentMediaTime()
    let result = work()
    let elapsedMs = (CACurrentMediaTime() - start) * 1000
    active[keyPath: metric].calls += 1
    active[keyPath: metric].maxMs = max(active[keyPath: metric].maxMs, elapsedMs)
    return result
  }

  var summary: String {
    let inputDelay = maxInputDelay.map { String(format: "%.1f", $0 * 1000) } ?? "n/a"
    return "motionMs=\(Int((lastMovement - start) * 1000)) wheelEvents=\(wheelEvents) offsetChanges=\(offsetChanges)"
      + " maxInputDelayMs=\(inputDelay)"
      + " maxMainGapMs=\(String(format: "%.1f", maxMainGap * 1000))"
      + " inspectorBodies=\(inspectorBodies) questionBodies=\(questionBodies)"
      + " markBodies=\(markBodies) activityBodies=\(activityBodies)"
      + " gradeLookup=\(gradeLookup.description) reviewEvent=\(reviewEvent.description)"
      + " pdfMarks=\(pdfMarks.description)"
  }
}

extension View {
  @ViewBuilder func traceInspectorScroll(_ pane: GradesView.Pane, items: Int) -> some View {
    if InspectorScrollLog.enabled {
      background(alignment: .topLeading) {
        InspectorScrollProbe(pane: pane, items: items)
          .frame(width: 0, height: 0).allowsHitTesting(false).accessibilityHidden(true)
      }
    } else {
      self
    }
  }
}

/// Placed inside the scroll content so its enclosing NSScrollView is the one being measured.
private struct InspectorScrollProbe: NSViewRepresentable {
  let pane: GradesView.Pane
  let items: Int

  func makeNSView(context: Context) -> Monitor {
    let view = Monitor()
    view.pane = pane
    view.items = items
    return view
  }

  func updateNSView(_ view: Monitor, context: Context) {
    view.pane = pane
    view.items = items
    view.attach()
  }

  static func dismantleNSView(_ view: Monitor, coordinator: ()) { view.detach() }

  final class Monitor: NSView {
    var pane = GradesView.Pane.grades
    var items = 0
    private weak var scroll: NSScrollView?
    private var wheelMonitor: Any?
    private var timer: Timer?
    private var sample: InspectorScrollSample?
    private var lastY: CGFloat = 0

    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      attach()
    }

    func attach() {
      guard let next = enclosingScrollView, window != nil else {
        detach()
        return
      }
      guard next !== scroll else { return }
      detach()
      scroll = next
      lastY = next.contentView.bounds.minY
      next.contentView.postsBoundsChangedNotifications = true
      NotificationCenter.default.addObserver(
        self, selector: #selector(offsetChanged(_:)),
        name: NSView.boundsDidChangeNotification, object: next.contentView)
      wheelMonitor = NSEvent.addLocalMonitorForEvents(matching: .scrollWheel) { [weak self] event in
        guard let self, let scroll = self.scroll else { return event }
        let now = ProcessInfo.processInfo.systemUptime
        guard self.contains(event, in: scroll) else { return event }
        let sample = self.movement(at: now, in: scroll)
        sample.wheelEvents += 1
        if event.timestamp > 0 { sample.maxInputDelay = max(sample.maxInputDelay ?? 0, now - event.timestamp) }
        return event
      }
    }

    private func contains(_ event: NSEvent, in scroll: NSScrollView) -> Bool {
      guard let window = scroll.window else { return false }
      let point = event.locationInWindow
      if let target = event.window {
        return target === window && scroll.bounds.contains(scroll.convert(point, from: nil))
      }
      // AppKit supplies screen coordinates for a windowless wheel event.
      let local = scroll.convert(window.convertPoint(fromScreen: point), from: nil)
      return scroll.bounds.contains(local)
        && NSWindow.windowNumber(at: point, belowWindowWithWindowNumber: 0) == window.windowNumber
    }

    func detach() {
      finish()
      if let wheelMonitor { NSEvent.removeMonitor(wheelMonitor) }
      wheelMonitor = nil
      NotificationCenter.default.removeObserver(
        self, name: NSView.boundsDidChangeNotification, object: scroll?.contentView)
      scroll = nil
    }

    @objc private func offsetChanged(_ notification: Notification) {
      guard let scroll, scroll.contentView.bounds.minY != lastY else { return }
      let sample = movement(at: ProcessInfo.processInfo.systemUptime, in: scroll)
      sample.offsetChanges += 1
      lastY = scroll.contentView.bounds.minY
    }

    private func movement(at now: TimeInterval, in scroll: NSScrollView) -> InspectorScrollSample {
      if let sample {
        sample.lastMovement = now
        return sample
      }
      let sample = InspectorScrollSample(at: now)
      self.sample = sample
      InspectorScrollSample.active = sample
      let size = scroll.contentView.bounds.size
      let height = Int(scroll.documentView?.bounds.height ?? 0)
      InspectorScrollLog.write("begin pane=\(pane.rawValue) items=\(items) y=\(Int(lastY))"
        + " viewport=\(Int(size.width))x\(Int(size.height)) contentHeight=\(height)")
      let timer = Timer(
        timeInterval: 1.0 / 60, target: self, selector: #selector(tick(_:)), userInfo: nil, repeats: true)
      RunLoop.main.add(timer, forMode: .common)
      self.timer = timer
      return sample
    }

    @objc private func tick(_ timer: Timer) {
      guard let sample else { return }
      let now = ProcessInfo.processInfo.systemUptime
      sample.maxMainGap = max(sample.maxMainGap, now - sample.lastTick)
      sample.lastTick = now
      if now - sample.lastMovement >= 0.25 { finish() }
    }

    private func finish() {
      guard let sample else { return }
      timer?.invalidate()
      timer = nil
      InspectorScrollLog.write("end pane=\(pane.rawValue) y=\(Int(lastY)) \(sample.summary)")
      if InspectorScrollSample.active === sample { InspectorScrollSample.active = nil }
      self.sample = nil
    }
  }
}
