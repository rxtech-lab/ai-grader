import AppKit
import GraderKit
import SwiftUI

enum Editor: String, Identifiable {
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
  case exportChat = "Export Assistant"
  case bin = "Recycle Bin"
  case containers = "Grading Containers"
  case release = "Release Notes"
  case directory = "Student Directory"
  case classReport = "Class Grades"
  case regrade = "Grade / Regrade"
  case batchGrade = "Grade Selected Submissions"
  case containerSettings = "Container Settings"
  var id: Self { self }
}
private struct WorkspaceWindow: NSViewRepresentable {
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
  @Environment(\.openWindow) private var openWindow
  @SceneStorage("grader.gradebook") private var savedBook = ""
  @SceneStorage("grader.course") private var savedCourse = -1
  @SceneStorage("grader.homework") private var savedRoute = ""
  @SceneStorage("grader.student") private var savedRow = ""
  @State private var removal: String?
  private var ackKey: String {
    "AcknowledgedNotes.\(Bundle.main.object(forInfoDictionaryKey:"GraderVersion") ?? "development").\(Bundle.main.object(forInfoDictionaryKey:"CFBundleVersion") ?? "0")"
  }
  var body: some View {
    Group {
      if model.client == nil {
        VStack(spacing: 16) {
          if model.connectionEnded {
            Image(systemName: "exclamationmark.triangle").font(.largeTitle)
          } else {
            ProgressView()
          }
          Text(model.status.isEmpty ? "Starting grading service…" : model.status)
          if model.connectionEnded { Button("Restart Service") { model.start() } }
        }.frame(maxWidth: .infinity, maxHeight: .infinity)
      } else if model.state?.state == "Ready" {
        workspace
      } else {
        VStack(spacing: 18) {
          Image(systemName: "lock.rectangle").font(.system(size: 42))
          Text(model.state?.state ?? "Connecting").font(.title)
          if let error = model.unlockError {
            Text(error).accessibilityIdentifier("handoff-error").textSelection(.enabled)
          }
          if model.waiting {
            ProgressView("Waiting for your browser")
            Button("Cancel Unlock") { model.cancelUnlock() }
          } else {
            Button(model.state?.unlocked == true ? "Choose Database…" : "Continue with Passkey") {
              if model.state?.unlocked == true { model.sheet = .database } else { model.unlock() }
            }.buttonStyle(.borderedProminent).accessibilityIdentifier("unlock-gradebook")
            Button("Database Settings…") { model.sheet = .database }
          }
        }.frame(maxWidth: .infinity, maxHeight: .infinity)
      }
    }
    .frame(minWidth: 820, minHeight: 520)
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
          ?? list.first?.id
      {
        model.selectCourse(id)
      }
    }
    .onChange(of: model.homeworks) { _, hws in
      if savedBook == model.book, let hw = hws.first(where: { $0.route == savedRoute }) {
        model.open(hw, row: savedRow)
      }
    }
    .onChange(of: model.review.selected) { _, id in
      if let id {
        savedRow = id
        savedRoute = model.activeRoute
        savedCourse = model.course ?? -1
        savedBook = model.book
      }
    }
    .sheet(item: $model.sheet) { editor in
      EditorView(
        model: model, editor: editor,
        onAcknowledge: { UserDefaults.standard.set(true, forKey: ackKey) })
    }
    .overlay {
      if model.client != nil && !model.status.isEmpty {
        ProgressView(model.status).padding(24).background(
          .regularMaterial, in: RoundedRectangle(cornerRadius: 12))
      }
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
    }
  }

  private var workspace: some View {
    NavigationSplitView {
      List {
        Section("Classes") {
          ForEach(model.courses) { c in
            Button {
              savedRoute = ""
              model.selectCourse(c.id)
              savedCourse = c.id
              savedBook = model.book
            } label: {
              Label(c.label, systemImage: c.id == model.course ? "folder.fill" : "folder")
            }.accessibilityIdentifier("class-\(c.id)").contextMenu {
              Button("Edit Class…") {
                model.selectCourse(c.id)
                model.sheet = .editClass
              }
              Button("Roster…") {
                model.selectCourse(c.id)
                model.sheet = .roster
              }
              Button("View Class Grades…") {
                model.selectCourse(c.id)
                model.sheet = .classReport
              }
              Button("Delete Class…", role: .destructive) { removal = "/api/classes/\(c.id)" }
            }
          }
        }
        Section("Homework") {
          ForEach(model.homeworks) { hw in
            Button {
              model.open(hw)
            } label: {
              Label(hw.name, systemImage: hw.route == model.activeRoute ? "doc.fill" : "doc")
            }
            .accessibilityIdentifier("homework-" + hw.id).contextMenu {
              Button("Edit Rubric…") {
                model.open(hw)
                model.sheet = .rubric
              }
              Button("Rename…") {
                model.open(hw)
                model.sheet = .rename
              }
              Button("Delete Homework…", role: .destructive) { removal = hw.route }
            }
          }
        }
      }.listStyle(.sidebar).navigationSplitViewColumnWidth(min: 160, ideal: 215)
        .toolbar {
          Menu {
            ForEach([Editor.newClass, .roster, .newHomework, .importHomework], id: \.self) { e in
              Button(e.rawValue + "…") { model.sheet = e }.disabled(
                e != .newClass && model.course == nil)
            }
          } label: {
            Label("Manage", systemImage: "plus")
          }
        }
    } content: {
      VStack(alignment: .leading, spacing: 0) {
        Picker("Queue", selection: $model.review.filter) {
          ForEach(QueueFilter.allCases, id: \.self) { Text($0.rawValue).tag($0) }
        }
        .labelsHidden().pickerStyle(.segmented).padding(8)
        List(selection: Binding(get: { model.review.selected }, set: { model.selectRow($0) })) {
          ForEach(model.review.visible) { row in
            VStack(alignment: .leading) {
              Text(row.name)
              Text(row.displayId).font(.caption).foregroundStyle(.secondary)
            }.tag(row.id).accessibilityIdentifier("student-" + row.id).accessibilityLabel(
              "\(row.name), \(row.displayId)")
          }
        }.searchable(text: $model.review.search, placement: .sidebar, prompt: "Search students")
      }.navigationSplitViewColumnWidth(min: 200, ideal: 255)
    } detail: {
      if let hw = model.review.session?.homework {
        SubmissionView(model: model).navigationTitle(hw.name)
          .inspector(isPresented: $model.showGrades) {
            GradesView(model: model).inspectorColumnWidth(min: 205, ideal: 280, max: 430)
          }
      } else {
        ContentUnavailableView("Select Homework", systemImage: "doc.text")
      }
    }.toolbar {
      if !model.activeRoute.isEmpty {
        Button {
          model.grade()
        } label: {
          Label("Grade / Regrade", systemImage: "checkmark.circle")
        }.disabled((model.review.current?.queue ?? -1) < 0)
        Menu("Homework") {
          ForEach([Editor.source, .rubric, .export], id: \.self) { e in
            Button(e.rawValue + "…") { model.sheet = e }
          }
          Button("Grade Selected Submissions…") {
            model.sheet = model.review.session?.prepared == true ? .batchGrade : .source
          }
          Button("Grade All Pending") {
            guard model.review.session?.prepared == true else {
              model.sheet = .source
              return
            }
            model.perform("Queuing submissions…") {
              try await model.action(model.activeRoute + "/grade", values: ["skipCompleted": true])
            }
          }
          Button("Cancel Grading") {
            model.perform("Canceling grading…") {
              try await model.action(model.activeRoute + "/cancel")
            }
          }
          if let row = model.review.current, row.queue >= 0 {
            Button("Cancel Selected Submission") {
              model.perform("Canceling submission…") {
                try await model.action(
                  model.activeRoute + "/cancel", values: ["indices": [row.queue]])
              }
            }
          }
        }
        Button {
          model.showGrades.toggle()
        } label: {
          Label("Grades", systemImage: "sidebar.right")
        }
      }
      Menu("Admin") {
        ForEach(
          [
            Editor.database, .directory, .assistant, .exportChat, .containers, .containerSettings,
            .bin, .release,
          ], id: \.self
        ) { e in Button(e.rawValue + "…") { model.sheet = e } }
      }
    }
    .safeAreaInset(edge: .bottom) {
      if let offline = model.offline { Text("Reconnecting · " + offline).font(.caption).padding(4) }
    }
    .background(StudentKeys(move: moveStudent))
    .focusedSceneValue(
      \.studentActions,
      StudentActions(
        move: moveStudent, inspector: { model.showGrades.toggle() },
        grades: { model.showGrades = true }, submission: { model.showGrades = false },
        grade: { model.grade() }))
  }
  private func moveStudent(_ delta: Int) {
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
            .option, .command,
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
struct GradesView: View {
  @ObservedObject var model: Workspace
  @FocusState private var focused: Int?
  @State private var marking: MarkSelection?
  var body: some View {
    ScrollView {
      if let row = model.review.current, let snap = model.review.session {
        VStack(alignment: .leading, spacing: 14) {
          Text("Grades").font(.headline)
          Text(row.name).font(.title3)
          ForEach(Array(snap.homework.questions.enumerated()), id: \.offset) { i, q in
            if let key = model.key(i) {
              let grade = model.review.grades(row).first { $0.index == i }
              VStack(alignment: .leading, spacing: 5) {
                Text(q.title).font(.headline)
                HStack {
                  if model.review.jobs[row.queue]?.active == true && model.drafts[key] == nil {
                    let score = grade?.score.formatted(.number.grouping(.never)) ?? ""
                    Text(score).accessibilityLabel("\(q.title) score").accessibilityValue(score)
                      .accessibilityIdentifier("score-\(row.id)-\(i)")
                  } else {
                    TextField(
                      "Score",
                      text: Binding(
                        get: { model.scoreText(i) },
                        set: { text in
                          if text != model.scoreText(i) { model.drafts[key] = Draft(text) }
                        })
                    )
                    .accessibilityLabel("\(q.title) score").accessibilityIdentifier(
                      "score-\(row.id)-\(i)"
                    ).focused($focused, equals: i)
                    .disabled(row.record < 0)
                    .onSubmit {
                      _ = model.submit(key)
                      focused = i
                    }.frame(maxWidth: 90)
                  }
                  Text("/ \(q.totalPoints.formatted())")
                }
                if let message = model.drafts[key]?.error { Text(message).foregroundStyle(.red) }
                if let feedback = grade?.feedback, !feedback.isEmpty {
                  Text(feedback).textSelection(.enabled)
                }
                ForEach(Array((grade?.annotations ?? []).enumerated()), id: \.offset) { j, m in
                  Button {
                    let edit = MarkSelection(key: key, mark: m, position: j)
                    model.documentMark = edit
                    marking = edit
                  } label: {
                    Label(m.note ?? m.quote ?? "Page \(m.page)", systemImage: "note.text")
                  }
                }
              }
              Divider()
            }
          }
          if let r = model.review.record(row) {
            Text(r.feedback).textSelection(.enabled)
            if let evidence = r.memberEvidence { Text(evidence) }
          }
          if let j = model.review.jobs[row.queue] {
            Text("Activity").font(.headline)
            Text(j.error ?? j.status)
            ForEach(Array((j.log ?? []).enumerated()), id: \.offset) { _, entry in
              Text(entry.text).font(.caption)
            }
          }
        }.padding()
      }
    }.onChange(of: focused) { _, i in if let i { model.focusCriterion = i } }
      .onChange(of: model.focusRevision) { _, _ in focused = model.focusCriterion }
      .sheet(item: $marking) { MarkEditor(model: model, selection: $0) }
  }
}
