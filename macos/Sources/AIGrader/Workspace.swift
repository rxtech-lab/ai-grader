import AppKit
import GraderKit
import SwiftUI

struct HomeworkDisplayKey: Hashable {
  let book, route: String
}

@MainActor
final class Workspace: ObservableObject {
  @Published var client: Client?
  @Published var state: DatabaseState?
  @Published var courses: [Course] = []
  @Published var homeworks: [Homework] = []
  @Published var course: Int?
  @Published var review = Review()
  @Published var drafts: [EditKey: Draft] = [:]
  @Published var displayTotals: [HomeworkDisplayKey: Double] = [:]
  @Published var error: String?
  @Published var status = ""
  @Published var offline: String?
  @Published var waiting = false
  @Published var unlockError: String?
  @Published var connectionEnded = false
  @Published var focusCriterion: Int?
  @Published var focusRevision = 0
  @Published var documentMark: MarkSelection?
  @Published var showGrades = true
  @Published var sheet: Editor?
  /// Models each agent offers, keyed by agent ("" is the grading provider).
  @Published var modelCatalog: [String: [ModelOption]] = [:]
  /// Installed ACP clients available for grading and assistant chat.
  @Published var acpClients: [ACPClientSummary] = []
  private(set) var assistant = AssistantSession()
  let notifier = GradingNotifier()
  private var service: Service?
  private var startup: Task<Void, Never>?
  private var subscription: Task<Void, Never>?
  private var gradingEvents: Task<Void, Never>?
  private var gradingEventsGeneration = ""
  private var handoff: Task<Void, Never>?
  private var page = UUID()
  private var inflight: [EditKey: UUID] = [:]
  private(set) var activeRoute = ""
  let relaunch = UpdateLaunch(bundle: Bundle.main.bundleURL)
  var options = ServiceLaunchOptions(arguments: [])
  var book: String { state?.gradebookId ?? "" }
  var generation: String { state?.generation ?? "" }
  var displayKey: HomeworkDisplayKey { HomeworkDisplayKey(book: book, route: activeRoute) }
  var displayTotal: Double? { displayTotals[displayKey] }
  weak var window: NSWindow?
  var openWorkspace: (() -> Void)?

  init() {
    notifier.onOpenTarget = { [weak self] target in
      self?.openNotificationTarget(target)
    }
  }
  private func showWorkspace() {
    NSApp.unhide(nil)
    NSApp.activate(ignoringOtherApps: true)
    guard let window else {
      openWorkspace?()
      return
    }
    if window.isMiniaturized { window.deminiaturize(nil) }
    if !window.collectionBehavior.contains(.canJoinAllSpaces) {
      window.collectionBehavior.insert(.moveToActiveSpace)
    }
    window.makeKeyAndOrderFront(nil)
    if !window.isVisible { openWorkspace?() }
  }
  func stop() {
    assistant = AssistantSession()
    startup?.cancel()
    gradingEvents?.cancel()
    gradingEvents = nil
    gradingEventsGeneration = ""
    cancelUnlock()
    leaveHomework()
    service?.stop()
    service = nil
    let old = client
    client = nil
    modelCatalog = [:]
    acpClients = []
    Task { await old?.close() }
  }
  func start() {
    stop()
    state = nil
    course = nil
    courses = []
    homeworks = []
    sheet = nil
    connectionEnded = false
    status = "Starting grading service…"
    let process = Service()
    service = process
    startup = Task { [self, process] in
      do {
        options = try relaunch.consume(
          for: Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "",
          arguments: CommandLine.arguments)
        guard let exe = Bundle.main.url(forAuxiliaryExecutable: "grader-service") else {
          throw GraderError("The bundle is missing grader-service.")
        }
        let connected = try await process.start(executable: exe, options: options) { [weak self, weak process] code in
          guard let self, self.service === process else { return }
          self.disconnected(
            process?.failureReason.map { "The grading service stopped: \($0)." }
              ?? "The grading service stopped (exit \(code)).")
        }
        guard service === process else { return }
        client = connected
        try await refreshDatabase()
      } catch {
        guard service === process, !Task.isCancelled else { return }
        disconnected(error.localizedDescription)
      }
      if service === process { status = "" }
    }
  }
  private func disconnected(_ reason: String) {
    stop()
    connectionEnded = true
    status = reason
    showWorkspace()
    state = nil
    sheet = nil
    waiting = false
  }
  func refreshDatabase() async throws {
    guard let client else { return }
    let next: DatabaseState = try await client.get("/api/database")
    if next.generation != generation {
      assistant = AssistantSession()
      gradingEvents?.cancel()
      gradingEvents = nil
      gradingEventsGeneration = ""
      leaveHomework()
      courses = []
      course = nil
      homeworks = []
    }
    state = next
    if next.state == "Ready" {
      let catalog: Catalog = try await client.get("/api/classes", generation: next.generation)
      guard generation == next.generation else { return }
      courses = catalog.classes
      if !catalog.legacy.isEmpty { courses.append(.unassigned) }
      for pending in try journal.pending(book: book) {
        do { try await deliver(pending) } catch {
          self.error =
            "Pending annotation for \(pending.edit.studentId): \(error.localizedDescription)"
        }
      }
      await refreshAgentCatalog()
      startGradingEvents(generation: next.generation)
    }
  }
  func refreshAgentCatalog() async {
    guard let client, state?.state == "Ready" else { return }
    struct SettingsAgents: Decodable {
      let acpClients: [ACPClientSummary]?
    }
    if let payload: SettingsAgents = try? await client.get("/api/settings", generation: generation) {
      acpClients = payload.acpClients ?? []
    }
  }
  func selectCourse(_ id: Int?) {
    leaveHomework()
    course = id
    homeworks = []
    guard let client, let id else { return }
    let gen = generation
    Task {
      do {
        let result: [Homework]
        if id == 0 {
          let catalog: Catalog = try await client.get("/api/classes", generation: gen)
          result = catalog.legacy
        } else {
          let detail: CourseDetail = try await client.get("/api/classes/\(id)", generation: gen)
          result = detail.homeworks.map(\.homework)
        }
        if id == course && gen == generation { homeworks = result }
      } catch { if id == course && gen == generation { self.error = error.localizedDescription } }
    }
  }
  func unlock() {
    guard handoff == nil, let client else { return }
    waiting = true
    unlockError = nil
    handoff = Task {
      defer {
        waiting = false
        handoff = nil
      }
      do {
        try await client.unlock { url in await MainActor.run { NSWorkspace.shared.open(url) } }
        showWorkspace()
        try await refreshDatabase()
        if let key = state?.active, state?.state != "Ready" {
          try await activate(["key": key])
        } else if state?.state != "Ready" {
          sheet = .database
        }
      } catch {
        if !Task.isCancelled {
          unlockError = error.localizedDescription
          NSApp.activate(ignoringOtherApps: true)
          announce(error.localizedDescription)
          if sheet == .database { self.error = error.localizedDescription }
        }
      }
    }
  }
  func cancelUnlock() { handoff?.cancel() }
  func activate(_ values: [String: Any]) async throws {
    try await action(
      "/api/database/activate", values: values.merging(["generation": generation]) { _, new in new }
    )
    try await refreshDatabase()
  }
}

extension Workspace {
  func action(
    _ path: String, values: [String: Any] = [:], method: String = "POST", delete: Bool = false
  ) async throws {
    guard let client else { throw GraderError("Restart the grading service.") }
    let gen = generation
    var token: String?
    if delete {
      let result: [String: String] = try await client.send(
        "/api/recycle-bin/confirm-delete", generation: gen, body: ["path": path])
      token = result["confirmation"]
    }
    _ = try await client.bytes(
      path, generation: gen, method: method,
      body: method == "DELETE" ? nil : JSONSerialization.data(withJSONObject: values),
      confirmation: token)
  }
  func deliver(_ item: PendingMark) async throws {
    guard let client, item.edit.gradebookId == book else {
      throw GraderError("Open the gradebook containing this edit.")
    }
    let gen = generation
    var confirmation: String?
    if item.edit.annotation == nil {
      let reply: [String: String] = try await client.send(
        "/api/recycle-bin/confirm-delete", generation: gen,
        body: ["path": item.route + "/annotation"])
      confirmation = reply["confirmation"]
    }
    _ = try await client.bytes(
      item.route + "/annotation", generation: gen, method: "POST",
      body: JSONEncoder().encode(item.edit), confirmation: confirmation)
    try journal.finish(item)
  }
  func perform(_ label: String, _ operation: @escaping @MainActor () async throws -> Void) {
    Task {
      status = label
      defer { status = "" }
      do { try await operation() } catch { self.error = error.localizedDescription }
    }
  }
  /// Loads (once per service) the models an agent offers from the Go service.
  @discardableResult
  func loadModels(_ agent: String, reload: Bool = false) async throws -> [ModelOption] {
    if !reload, let cached = modelCatalog[agent], !cached.isEmpty { return cached }
    guard let client else { throw GraderError("Start the service.") }
    let encoded = agent.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? agent
    let query = agent.isEmpty ? "" : "?agent=\(encoded)"
    let models: [ModelOption] = try await client.get("/api/models" + query, generation: generation)
    modelCatalog[agent] = models
    return models
  }
  func identifyGroupMembers(_ reports: [Row]) {
    guard let snapshot = review.session, !reports.isEmpty else { return }
    Task { _ = await notifier.requestAuthorizationIfNeeded() }
    let route = activeRoute
    let gen = generation
    perform("Queuing group identification…") { [self] in
      guard generation == gen, activeRoute == route else { return }
      try await action(
        route + "/identify-groups",
        values: ["homeworkGeneration": snapshot.generation, "rowIds": reports.map(\.id)])
    }
  }
  func grade() {
    guard let row = review.current, row.queue >= 0 else { return }
    sheet = .regrade
  }
}

extension Workspace {
  var supportDirectory: URL {
    options.directory.map { URL(fileURLWithPath: $0) }
      ?? FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
      .appendingPathComponent("AI Grader")
  }
  var journal: Journal { Journal(support: supportDirectory) }
  func leaveHomework() {
    page = UUID()
    subscription?.cancel()
    subscription = nil
    activeRoute = ""
    review = Review()
    offline = nil
    focusCriterion = nil
  }
  func open(_ homework: Homework, row: String? = nil) {
    leaveHomework()
    let token = page
    let gen = generation
    let route = homework.route
    activeRoute = route
    guard let client else { return }
    subscription = Task {
      var restore = row
      while !Task.isCancelled && token == page {
        do {
          let initial: Snapshot = try await client.get(route, generation: gen)
          guard token == page else { return }
          review.apply(initial, reconnect: true)
          if let id = restore, initial.rows.contains(where: { $0.id == id }) {
            review.selected = id
          }
          restore = nil
          offline = nil
          try await client.events(route, generation: gen) { type, data in
            await MainActor.run {
              InspectorScrollSample.measure(\.reviewEvent) {
                self.applyReviewEvent(type, data: data, page: token)
              }
            }
          }
        } catch { if page == token { offline = error.localizedDescription } }
        if page == token { offline = offline ?? "Reconnecting to homework…" }
        try? await Task.sleep(for: .seconds(1))
      }
    }
  }
  @discardableResult func submit(_ key: EditKey) -> Bool {
    guard var draft = drafts[key] else { return true }
    guard key.book == book, key.route == activeRoute, let client,
      let questions = review.session?.homework.questions, questions.indices.contains(key.criterion)
    else { return false }
    let maximum = questions[key.criterion].totalPoints
    guard let score = draft.score(upTo: maximum) else {
      draft.error = "Enter a score from 0 to \(maximum.formatted())."
      drafts[key] = draft
      announce(draft.error!)
      return false
    }
    if inflight[key] != nil {
      inflight[key] = draft.revision
      return true
    }
    let revision = draft.revision
    let gen = generation
    let token = page
    inflight[key] = revision
    Task {
      defer {
        // A newer draft may still be in progress. Send it only if it was submitted.
        if let requested = inflight.removeValue(forKey: key), requested != revision,
          drafts[key]?.revision == requested, key.route == activeRoute, key.book == book {
          submit(key)
        }
      }
      do {
        let payload: [String: Any] = ["studentId": key.row, "index": key.criterion, "score": score]
        _ = try await client.bytes(
          key.route + "/score", generation: gen, method: "POST",
          body: JSONSerialization.data(withJSONObject: payload))
        if page == token {
          let snapshot: Snapshot = try await client.get(key.route, generation: gen)
          if page == token { review.apply(snapshot, reconnect: true) }
        }
        if drafts[key]?.revision == revision {
          drafts.removeValue(forKey: key)
        }
      } catch {
        if drafts[key]?.revision == revision { drafts[key]?.error = error.localizedDescription }
        announce("Score for \(key.row), question \(key.criterion+1): \(error.localizedDescription)")
      }
    }
    return true
  }
  @discardableResult func selectRow(_ id: String?) -> Bool {
    guard let id, review.session?.rows.contains(where: { $0.id == id }) == true else { return false }
    guard id != review.selected else { return true }
    let currentDrafts = drafts.keys.filter {
      $0.book == book && $0.route == activeRoute && $0.row == review.selected
    }
    for pending in currentDrafts where !submit(pending) {
      focusCriterion = pending.criterion
      focusRevision += 1
      return false
    }
    review.selected = id
    documentMark = nil
    if let selected = review.current,
      selected.record < 0 || review.jobs[selected.queue]?.active == true {
      focusCriterion = nil
    }
    focusRevision += 1
    return true
  }

  private func applyReviewEvent(_ type: String, data: Data, page token: UUID) {
    guard page == token else { return }
    let before = review.current.map { review.matches($0) }
    if type == "session", let snap = try? JSONDecoder().decode(Snapshot.self, from: data) {
      review.apply(snap)
    }
    if type == "job", let job = try? JSONDecoder().decode(Job.self, from: data) {
      review.jobs[job.index] = job
    }
    if let row = review.current, let before, before != review.matches(row) {
      announce(
        "\(row.name) \(review.matches(row) ? "now matches" : "has left") \(review.filter.rawValue)"
      )
    }
  }
}

extension Workspace {
  func announce(_ text: String) {
    NSAccessibility.post(
      element: NSApp as Any, notification: .announcementRequested,
      userInfo: [.announcement: text, .priority: NSAccessibilityPriorityLevel.high.rawValue])
  }
  func key(_ index: Int) -> EditKey? {
    guard let id = review.selected, !activeRoute.isEmpty else { return nil }
    return EditKey(book: book, route: activeRoute, row: id, criterion: index)
  }

  private func startGradingEvents(generation gen: String) {
    guard let client, !gen.isEmpty, gradingEvents == nil || gradingEventsGeneration != gen else { return }
    gradingEvents?.cancel()
    gradingEventsGeneration = gen
    gradingEvents = Task { [weak self] in
      while !Task.isCancelled {
        do {
          try await client.events("/api/grading", generation: gen) { type, data in
            guard type == "gradingComplete",
              let event = try? JSONDecoder().decode(GradingCompletionEvent.self, from: data)
            else { return }
            await MainActor.run { [weak self] in
              guard let self, self.generation == gen else { return }
              self.handleGradingComplete(event)
            }
          }
        } catch {
          if Task.isCancelled { return }
        }
        let stillCurrent = await MainActor.run { [weak self] in self?.generation == gen }
        guard stillCurrent else { return }
        try? await Task.sleep(for: .seconds(1))
      }
    }
  }

  private func handleGradingComplete(_ event: GradingCompletionEvent) {
    guard notifier.enabled else { return }
    notifier.notify(event)
    announce("\(event.title). \(event.body)")
  }

  private func openNotificationTarget(_ target: GradingNotificationTarget) {
    showWorkspace()
    guard state?.state == "Ready", let client else { return }
    if activeRoute == target.route { return }
    if course == target.classId,
      let homework = homeworks.first(where: { $0.id == target.homeworkId }) {
      open(homework)
      return
    }
    let gen = generation
    course = target.classId
    Task {
      do {
        let result: [Homework]
        if target.classId == 0 {
          let catalog: Catalog = try await client.get("/api/classes", generation: gen)
          result = catalog.legacy
        } else {
          let detail: CourseDetail = try await client.get(
            "/api/classes/\(target.classId)", generation: gen)
          result = detail.homeworks.map(\.homework)
        }
        guard gen == generation else { return }
        course = target.classId
        homeworks = result
        if let homework = result.first(where: { $0.id == target.homeworkId }) {
          open(homework)
        }
      } catch {
        if gen == generation { self.error = error.localizedDescription }
      }
    }
  }
}
