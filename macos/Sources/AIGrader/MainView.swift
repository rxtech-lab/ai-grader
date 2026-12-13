import AppKit
import GraderKit
import SwiftUI

enum Editor: String, Identifiable, Codable {
  case database = "Database"
  case newClass = "New Class"
  case editClass = "Edit Class"
  case roster = "Class Roster"
  case newHomework = "New Homework"
  case importHomework = "Import Homework"
  case rubric = "Edit Rubric"
  case rename = "Rename Homework"
  case source = "Submission Files"
  case export = "Export Grades"
  case assistant = "Assistant"
  case bin = "Recycle Bin"
  case containers = "Grading Containers"
  case release = "Release Notes"
  case directory = "Student Directory"
  case classReport = "Class Grades"
  case reviewGrading = "Review Grading"
  case regrade = "Grade / Regrade"
  case batchGrade = "Grade Selected Submissions"
  case gradePending = "Grade All Pending"
  var id: Self { self }
  var symbol: String {
    switch self {
    case .database: return "cylinder.split.1x2"
    case .newClass: return "folder.badge.plus"
    case .editClass: return "pencil"
    case .roster: return "person.3"
    case .newHomework: return "doc.badge.plus"
    case .importHomework: return "square.and.arrow.down"
    case .rubric: return "list.bullet.clipboard"
    case .rename: return "character.cursor.ibeam"
    case .source: return "tray.and.arrow.down"
    case .export: return "square.and.arrow.up"
    case .assistant: return "sparkles"
    case .bin: return "trash"
    case .containers: return "shippingbox"
    case .release: return "newspaper"
    case .directory: return "person.crop.rectangle.stack"
    case .classReport: return "chart.bar.doc.horizontal"
    case .reviewGrading: return "checkmark.bubble"
    case .regrade: return "checkmark.seal"
    case .batchGrade: return "checklist"
    case .gradePending: return "bolt"
    }
  }
}
struct WorkspaceWindow: NSViewRepresentable {
  let attach: (NSWindow) -> Void
  final class Observer: NSView {
    var attach: ((NSWindow) -> Void)?
    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      if let window { attach?(window) }
    }
  }
  func makeNSView(context: Context) -> Observer {
    let view = Observer()
    view.attach = attach
    return view
  }
  func updateNSView(_ view: Observer, context: Context) {
    view.attach = attach
    if let window = view.window { attach(window) }
  }
}

struct MainView: View {
  @ObservedObject var model: Workspace
  @Environment(\.openWindow) var openWindow
  @Environment(\.openSettings) var openSettings
  @AppStorage(SettingsCategory.storageKey) var settingsCategory = SettingsCategory.general.rawValue
  @SceneStorage("grader.gradebook") var savedBook = ""
  @SceneStorage("grader.course") var savedCourse = -1
  @SceneStorage("grader.homework") var savedRoute = ""
  @SceneStorage("grader.student") var savedRow = ""
  @State var removal: String?
  @State var inspectorPane = GradesView.Pane.grades
  @State var submissionsStudent: Row?
  @State var editingStudent: StudentEdit?
  @State var enrollmentRemoval: EnrollmentRemoval?
  @State var submissionRemoval: SubmissionRemoval?
  @State var stopGradingTarget: GradingControlTarget?
  @State var showGradingTeam = false
  @State var presentedQuestion: GroupQuestion?
  @State private var shownQuestionIDs: Set<GroupQuestion.ID> = []
  @State var renamingGroup: GroupRename?
  @State var expandedGroups: Set<String> = []
  var ackKey: String {
    let version = Bundle.main.object(forInfoDictionaryKey: "GraderVersion") ?? "development"
    let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") ?? "0"
    return "AcknowledgedNotes.\(version).\(build)"
  }
  var body: some View {
    Group {
      if model.client == nil {
        launchScreen
      } else if model.state?.state == "Ready" {
        workspace
      } else {
        unlockScreen
      }
    }
    .frame(minWidth: 900, minHeight: 560)
    .task { if model.client == nil && !model.connectionEnded { model.start() } }
    .background(
      WorkspaceWindow { window in
        model.window = window
        model.openWorkspace = { openWindow(id: "grader") }
      }
    )
    .onChange(of: model.client != nil) { _, ready in
      if ready && !UserDefaults.standard.bool(forKey: ackKey) { model.sheet = .release }
    }
    .onChange(of: model.courses) { _, list in
      if model.course == nil,
        let id = list.first(where: { savedBook == model.book && $0.id == savedCourse })?.id
          ?? list.first?.id {
        model.selectCourse(id)
      }
    }
    .onChange(of: model.homeworks) { _, hws in
      if model.activeRoute.isEmpty, savedBook == model.book,
        let homework = hws.first(where: { $0.route == savedRoute }) {
        model.open(homework, row: savedRow)
      }
    }
    .onChange(of: model.activeRoute) { _, _ in
      expandedGroups.removeAll()
      revealMember()
    }
    .onChange(of: model.review.selected, initial: true) { _, id in
      revealMember()
      if let id {
        savedRow = id
        savedRoute = model.activeRoute
        savedCourse = model.course ?? -1
        savedBook = model.book
      }
    }
    .onChange(of: model.review.groupQuestions.map(\.id), initial: true) { _, ids in
      shownQuestionIDs.formIntersection(ids)
      if ids.isEmpty { presentedQuestion = nil }
      if presentedQuestion != nil {
        shownQuestionIDs = Set(ids)
      } else {
        presentNextQuestion()
      }
    }
    .onChange(of: model.sheet) { _, editor in
      if editor == nil { presentNextQuestion() }
    }
    // Inspector and other native sheets don't use model.sheet. Wait for the window
    // to finish dismissing them before presenting a question that arrived meanwhile.
    .onReceive(NotificationCenter.default.publisher(for: NSWindow.didEndSheetNotification)
      .receive(on: RunLoop.main)) { notification in
      if notification.object as? NSWindow === model.window { presentNextQuestion() }
    }
    .sheet(item: $renamingGroup) { target in
      RenameGroupSheet(model: model, target: target)
    }
    .sheet(isPresented: $showGradingTeam) {
      NavigationStack {
        AgentSettings(model: model, teamOnly: true)
          .navigationTitle("Grading Team")
          .toolbar {
            ToolbarItem(placement: .cancellationAction) {
              Button("Close") { showGradingTeam = false }
            }
          }
      }
      .sheetFrame(width: 570, height: 640)
    }
    .sheet(item: $presentedQuestion) { question in
      GroupQuestionSheet(model: model, start: question.id)
        .onAppear { shownQuestionIDs = Set(model.review.groupQuestions.map(\.id)) }
    }
    .sheet(item: $model.sheet) { editor in
      EditorView(
        model: model, editor: editor,
        onAcknowledge: { UserDefaults.standard.set(true, forKey: ackKey) })
    }
    .overlay(alignment: .top) {
      if model.client != nil && !model.status.isEmpty {
        StatusOverlay(text: model.status).padding(.top, 12)
      }
    }
    .animation(.smooth(duration: 0.25), value: model.status)
    .alert(
      "Stop grading?",
      isPresented: Binding(
        get: { stopGradingTarget != nil }, set: { if !$0 { stopGradingTarget = nil } }),
      presenting: stopGradingTarget
    ) { target in
      Button("Stop Grading", role: .destructive) { changeGrading(target, paused: nil) }
      Button("Keep Queue", role: .cancel) {}
    } message: { _ in
      Text("This cancels active jobs and clears the queue for this homework. Saved grades are kept.")
    }
    .alert(
      "Grader",
      isPresented: Binding(get: { model.error != nil }, set: { if !$0 { model.error = nil } })
    ) {
      Button("OK") { model.error = nil }
    } message: {
      Text(model.error ?? "")
    }
    .alert(
      "Move to Recycle Bin?",
      isPresented: Binding(get: { removal != nil }, set: { if !$0 { removal = nil } })
    ) {
      Button("Move to Recycle Bin", role: .destructive) {
        if let path = removal {
          model.perform("Moving to Recycle Bin…") {
            try await model.action(path, method: "DELETE", delete: true)
            model.leaveHomework()
            try await model.refreshDatabase()
            model.selectCourse(model.courses.first?.id)
          }
        }
      }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("You can restore it later from the Recycle Bin.")
    }
  }

  private func presentNextQuestion() {
    guard presentedQuestion == nil, model.sheet == nil, model.window?.attachedSheet == nil else { return }
    presentedQuestion = model.review.groupQuestions.first { !shownQuestionIDs.contains($0.id) }
  }

  var workspace: some View {
    NavigationSplitView {
      sidebar
    } content: {
      studentList
    } detail: {
      Group {
        if let homework = model.review.session?.homework {
          SubmissionView(model: model, actions: workspaceToolbar)
            .navigationTitle(homework.name)
            .navigationSubtitle(model.review.current?.name ?? currentCourse?.name ?? "")
        } else {
          ContentUnavailableView(
            "Select Homework", systemImage: "doc.text",
            description: Text("Submissions and grades appear here."))
          .navigationTitle(currentCourse?.name ?? "AI Grader")
          .toolbar {
            GlassToolbarSpacer(flexible: true)
            workspaceToolbar
          }
        }
      }
      .inspector(isPresented: $model.showGrades) {
        Group {
          if model.review.session != nil {
            GradesView(model: model, pane: $inspectorPane) { presentedQuestion = $0 }
          } else {
            ContentUnavailableView("No Student Selected", systemImage: "person.crop.circle")
          }
        }
        .inspectorColumnWidth(min: 260, ideal: 320, max: 460)
      }
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      if let offline = model.offline {
        Label("Reconnecting · " + offline, systemImage: "wifi.exclamationmark")
          .font(.caption.weight(.medium))
          .padding(.horizontal, 14).padding(.vertical, 6)
          .glassCapsule(tint: .orange)
          .padding(.bottom, 10)
      }
    }
    .background(StudentKeys(move: moveStudent))
    .focusedSceneValue(
      \.studentActions,
      StudentActions(
        move: moveStudent, inspector: { model.showGrades.toggle() },
        grades: showStudentGrades, submission: { model.showGrades = false },
        grade: { model.grade() }))
  }

  func showStudentGrades() {
    inspectorPane = .grades
    model.showGrades = true
  }

  func moveStudent(_ delta: Int) {
    if let id = model.review.neighbor(delta) { model.selectRow(id) }
  }
}
// The AppKit field editor consumes arrow keys before SwiftUI's menu shortcuts.
// Route those events through the same action as the current window's Student menu.
private struct StudentKeys: NSViewRepresentable {
  let move: (Int) -> Void
  final class View: NSView {
    var move: ((Int) -> Void)?
    var monitor: Any?
    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      if let monitor {
        NSEvent.removeMonitor(monitor)
        self.monitor = nil
      }
      guard window != nil else { return }
      monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
        guard let self, let window = self.window, event.window === window,
          window.attachedSheet == nil,
          event.modifierFlags.intersection([.option, .command, .control, .shift]) == [
            .option, .command
          ],
          event.keyCode == 125 || event.keyCode == 126
        else { return event }
        self.move?(event.keyCode == 125 ? 1 : -1)
        return nil
      }
    }
    deinit { if let monitor { NSEvent.removeMonitor(monitor) } }
  }
  func makeNSView(context: Context) -> View { View() }
  func updateNSView(_ view: View, context: Context) { view.move = move }
}
