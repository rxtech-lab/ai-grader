import AppKit
import GraderKit
import SwiftUI

@MainActor func choosePath(save: Bool = false, directory: Bool = false, name: String = "") async
  -> URL?
{
  guard let window = NSApp.keyWindow ?? NSApp.mainWindow else { return nil }
  let panel: NSSavePanel
  if save {
    panel = NSSavePanel()
    panel.nameFieldStringValue = name
  } else {
    let open = NSOpenPanel()
    open.canChooseDirectories = directory
    open.canChooseFiles = !directory
    panel = open
  }
  return await withCheckedContinuation { c in
    panel.beginSheetModal(for: window) { c.resume(returning: $0 == .OK ? panel.url : nil) }
  }
}
struct MarkEditor: View {
  @ObservedObject var model: Workspace
  let selection: MarkSelection
  @Environment(\.dismiss) var dismiss
  @State private var note: String
  @State private var points: String
  @State private var adjust = false
  @State private var criterion: Int
  @State private var deleting = false
  @State private var pending: PendingMark?
  @State private var busy = false
  @State private var error = ""
  init(model: Workspace, selection: MarkSelection) {
    self.model = model
    self.selection = selection
    _note = State(initialValue: selection.mark.note ?? "")
    _points = State(initialValue: selection.mark.deducted.map { String($0) } ?? "")
    _criterion = State(initialValue: selection.key.criterion)
  }
  var body: some View {
    VStack(alignment: .leading) {
      Text(selection.position < 0 ? "Add Annotation" : "Edit Annotation").font(.title2)
      Form {
        Text(selection.mark.quote ?? "Page \(selection.mark.page)")
        Picker("Criterion", selection: $criterion) {
          ForEach(
            Array((model.review.session?.homework.questions ?? []).enumerated()), id: \.offset
          ) { i, q in Text(q.title).tag(i) }
        }.disabled(selection.position >= 0)
        TextField("Comment", text: $note, axis: .vertical).accessibilityIdentifier(
          "annotation-comment")
        TextField("Deduction", text: $points).accessibilityIdentifier("annotation-deduction")
        Toggle("Adjust the saved score", isOn: $adjust).accessibilityIdentifier("adjust-score")
      }.formStyle(.grouped).disabled(pending != nil)
      if !error.isEmpty { Text(error).foregroundStyle(.red) }
      HStack {
        if selection.position >= 0 && pending == nil {
          Button("Delete…", role: .destructive) { deleting = true }
        }
        Spacer()
        Button("Close") { dismiss() }
        Button(pending == nil ? "Save" : "Retry") { save(false) }.keyboardShortcut(.defaultAction)
      }
    }.padding(20).frame(minWidth: 440, minHeight: 360).frame(maxHeight: .infinity)
      .disabled(busy).overlay {
        if busy { ProgressView("Saving annotation…").padding().background(.regularMaterial) }
      }
      .alert("Delete Annotation?", isPresented: $deleting) {
        Button("Delete", role: .destructive) { save(true) }
        Button("Cancel", role: .cancel) {}
      }
  }
  func save(_ delete: Bool) {
    if let pending {
      send(pending)
      return
    }
    let old = selection.key
    let key = EditKey(book: old.book, route: old.route, row: old.row, criterion: criterion)
    var m = selection.mark
    m.note = note
    if points.isEmpty {
      m.deducted = nil
    } else if let n = Double(points), n.isFinite, n >= 0,
      let q = model.review.session?.homework.questions, q.indices.contains(criterion),
      n <= q[criterion].totalPoints
    {
      m.deducted = n
    } else {
      error = "Enter a deduction within the criterion maximum."
      return
    }
    let edit = MarkEdit(
      key: key, position: selection.position,
      expected: selection.position >= 0 ? selection.mark : nil, mark: delete ? nil : m,
      adjust: adjust)
    let item = PendingMark(route: key.route, edit: edit)
    do { try model.journal.persist(item) } catch {
      self.error = error.localizedDescription
      return
    }
    pending = item
    send(item)
  }
  func send(_ item: PendingMark) {
    busy = true
    Task {
      defer { busy = false }
      do {
        try await model.deliver(item)
        dismiss()
      } catch {
        if let response = error as? ServiceFailure, [400, 404, 409, 422].contains(response.status) {
          do {
            try model.journal.finish(item)
            pending = nil
          } catch {
            self.error = error.localizedDescription
            return
          }
        }
        self.error = error.localizedDescription
      }
    }
  }
}
struct EditorView: View {
  @ObservedObject var model: Workspace
  let editor: Editor
  let onAcknowledge: () -> Void
  @Environment(\.dismiss) var dismiss
  @State private var name = ""
  @State private var path = ""
  @State private var reference = ""
  @State private var driver = "sqlite"
  @State private var token = ""
  @State private var code = ""
  @State private var term = "Fall"
  @State private var year = Calendar.current.component(.year, from: Date())
  @State private var draft = ""
  @State private var message = ""
  @State private var format = "csv"
  @State private var agent = "codex"
  @State private var modelName = ""
  @State private var mode = "update"
  @State private var copyID = ""
  @State private var group = false
  @State private var create = false
  @State private var busy = false
  @State private var reset = false
  @State private var tested = ""
  @State private var people: [[String: Any]] = []
  @State private var entries: [[String: Any]] = []
  @State private var messages: [[String: String]] = []
  @State private var plan: [String: Any]?
  @State private var error = ""
  @State private var editingStudent: StudentEdit?
  @State private var match: MatchDraft?
  @State private var columns: [CriterionDraft] = []
  @State private var editingCriterion: CriterionDraft?
  @State private var reportPreview: NativeReport?
  @State private var maximum = "10"
  @State private var homeworkID = ""
  @State private var description = ""
  @State private var currentPath = ""
  @State private var currentBook = ""
  @State private var currentCourse: Int?
  @State private var queueIndex: Int?
  @State private var batchSelection: Set<Int> = []
  @State private var gradeGeneration: Int?
  private var gradableRows: [Row] {
    var seen = Set<Int>()
    return (model.review.session?.rows ?? []).filter {
      $0.queue >= 0 && seen.insert($0.queue).inserted
    }
  }
  @State private var capacity = 1
  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      Text(editor.rawValue).font(.title2)
      ScrollView {
        VStack(alignment: .leading, spacing: 12) { fields }.frame(
          maxWidth: .infinity, alignment: .leading
        ).padding(2)
      }
      if !error.isEmpty { Text(error).foregroundStyle(.red).textSelection(.enabled) }
      HStack {
        Spacer()
        Button(editor == .release ? "Continue" : "Close") {
          if editor == .release { onAcknowledge() }
          dismiss()
        }.keyboardShortcut(.cancelAction)
        if let label = saveLabel {
          Button(label) { work { try await save() } }.keyboardShortcut(.defaultAction)
        }
      }
    }.padding(20).frame(minWidth: 500, idealWidth: 590, minHeight: 460, idealHeight: 570).frame(
      maxHeight: .infinity
    )
    .disabled(busy && !model.waiting).overlay {
      if busy {
        ProgressView("Working…").padding(20).background(
          .regularMaterial, in: RoundedRectangle(cornerRadius: 10))
      }
    }
    .task {
      currentPath = model.activeRoute
      currentBook = model.book
      currentCourse = model.course
      queueIndex = model.review.current?.queue
      gradeGeneration = model.review.session?.generation
      do { try await load() } catch { self.error = error.localizedDescription }
    }
    .onDisappear { if editor == .database && model.waiting { model.cancelUnlock() } }
    .alert("Reset Saved Connections?", isPresented: $reset) {
      Button("Reset", role: .destructive) {
        work {
          try await model.action("/api/database/reset", values: ["generation": model.generation])
          try await model.refreshDatabase()
          dismiss()
        }
      }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("This removes the encrypted connection vault. Your database files remain on disk.")
    }
    .sheet(item: $editingStudent) {
      StudentSheet(model: model, original: $0.values, onSave: { work { try await load() } })
    }
    .sheet(item: $editingCriterion) { item in
      CriterionSheet(draft: item) { columns.store($0) }
    }
    .sheet(item: $reportPreview) { ReportSheet(report: $0) }
    .sheet(item: $match) {
      MatchSheet(model: model, route: currentPath, match: $0, onSave: { dismiss() })
    }
  }
  private var saveLabel: String? {
    switch editor {
    case .database: return model.state?.unlocked == true ? "Save and Use" : nil
    case .newClass, .newHomework: return "Create"
    case .editClass, .rubric, .rename, .containerSettings: return "Save"
    case .regrade, .batchGrade: return "Grade"
    case .importHomework, .source: return "Import"
    case .export, .classReport: return "Export…"
    default: return nil
    }
  }
  @ViewBuilder var fields: some View {
    switch editor {
    case .database:
      if model.waiting {
        ProgressView("Verify your passkey in the browser")
        Button("Cancel Unlock") { model.cancelUnlock() }
      } else if model.state?.unlocked != true {
        Button("Continue with Passkey") { model.unlock() }
      }
      ForEach(model.state?.profiles ?? [], id: \.self) { key in
        HStack {
          Text(key)
          Spacer()
          Button("Use") {
            work {
              try await model.activate(["key": key])
              dismiss()
            }
          }
          Button("Edit") {
            work {
              let p = try await json("/api/database/edit", ["key": key])
              applyProfile(p)
            }
          }
        }
      }
      Picker("Database type", selection: $driver) {
        Text("Local SQLite").tag("sqlite")
        Text("Turso").tag("turso")
        Text("PostgreSQL").tag("postgres")
      }
      if driver == "postgres" {
        SecureField("PostgreSQL connection string", text: $path)
      } else {
        TextField(driver == "sqlite" ? "SQLite file path" : "Turso URL", text: $path)
      }
      if driver == "turso" { SecureField("Database token", text: $token) }
      if driver == "sqlite" {
        HStack {
          Button("Open Database…") { Task { if let u = await choosePath() { path = u.path } } }
          Button("New Database…") {
            Task {
              if let u = await choosePath(save: true, name: "grader.db") {
                path = u.path
                create = true
              }
            }
          }
        }
      }
      Toggle("Create a gradebook at an empty destination", isOn: $create)
      Button("Test Connection") {
        work {
          let p = try await json("/api/database/probe", ["profile": profile])
          tested = p["kind"] as? String ?? ""
        }
      }
      if !tested.isEmpty { Text(tested) }
      Button("Import Legacy Connection") {
        work { applyProfile(try await json("/api/database/import", [:])) }
      }
      Button("Reset Saved Connections…", role: .destructive) { reset = true }
    case .newClass, .editClass:
      TextField("Class name", text: $name)
      TextField("Course number", text: $code)
      Picker("Term", selection: $term) {
        ForEach(["Fall", "Spring", "Summer", "Winter"], id: \.self) { Text($0) }
      }
      TextField("Year", value: $year, format: .number.grouping(.never))
      if editor == .newClass { pathPicker("Roster CSV") }
    case .roster, .directory:
      if editor == .roster {
        Button("Import Roster CSV…") {
          work {
            if let u = await choosePath() {
              try await model.action(classPath + "/roster", values: ["path": u.path])
              try await load()
            }
          }
        }
      }
      ForEach(people.indices, id: \.self) { i in
        Button("\(people[i]["name"] as? String ?? "") · \(people[i]["displayId"] as? String ?? "")")
        { editingStudent = StudentEdit(values: people[i]) }
      }
    case .newHomework, .rubric:
      if editor == .newHomework { TextField("Homework ID", text: $homeworkID) }
      TextField("Title", text: $name)
      TextField("Description", text: $description, axis: .vertical)
      TextField("Final points", text: $maximum)
      Toggle("Group work", isOn: $group)
      CriterionList(items: $columns, edit: { editingCriterion = $0 })
      if editor == .rubric {
        Picker("Save mode", selection: $mode) {
          Text("Update").tag("update")
          Text("Replace").tag("replace")
          Text("Copy").tag("copy")
        }
        if mode == "copy" { TextField("New ID", text: $copyID) }
      }
    case .rename: TextField("Homework name", text: $name)
    case .importHomework: pathPicker("Homework rubric file")
    case .source:
      pathPicker("Submission folder", folder: true)
      Button("Choose Archive or File…") { Task { if let u = await choosePath() { path = u.path } } }
      TextField("Optional reference", text: $reference)
    case .export:
      Picker("Format", selection: $format) {
        Text("CSV").tag("csv")
        Text("Excel").tag("xlsx")
      }
      Toggle("Graded students only", isOn: $group)
    case .assistant, .exportChat:
      Picker("Agent", selection: $agent) {
        Text("Codex").tag("codex")
        Text("Claude").tag("claude")
      }
      TextField("Model (optional)", text: $modelName)
      ForEach(messages.indices, id: \.self) { i in
        Text(messages[i]["text"] ?? "").textSelection(.enabled)
      }
      TextField("Message", text: $draft, axis: .vertical)
      Button("Send") { work { try await sendChat() } }.disabled(draft.isEmpty)
      if editor == .exportChat {
        ForEach(entries.indices, id: \.self) { i in
          Button(entries[i]["name"] as? String ?? "Saved export") {
            plan = entries[i]["plan"] as? [String: Any]
          }
        }
        if let plan {
          TextField("Export name", text: $name)
          Button("Save Export") {
            work {
              try await model.action("/api/export/saved", values: ["name": name, "plan": plan])
              try await load()
            }
          }
          Button("Preview Report…") {
            work {
              let report = try await json("/api/export/report", ["plan": plan])
              reportPreview = NativeReport(rows: report["rows"] as? [[String: Any]] ?? [])
            }
          }
          Button("Export Report…") {
            work {
              if let u = await choosePath(save: true, name: "Report.xlsx") {
                try await model.action(
                  "/api/export/write", values: ["path": u.path, "overwrite": true, "plan": plan])
              }
            }
          }
        }
      }
    case .bin:
      ForEach(entries.indices, id: \.self) { i in
        HStack {
          Text(entries[i]["name"] as? String ?? "")
          Spacer()
          Button("Restore") {
            work {
              try await model.action(
                "/api/recycle-bin/restore",
                values: ["id": entries[i]["id"]!, "kind": entries[i]["kind"]!])
              try await load()
              try await model.refreshDatabase()
            }
          }
        }
      }
    case .containers:
      Text(message)
      Button("Retry Recovery") {
        work {
          try await model.action("/api/containers/retry")
          try await load()
        }
      }
      ForEach(entries.indices, id: \.self) { i in
        Button(
          "\(entries[i]["student"] as? String ?? "") · \(entries[i]["status"] as? String ?? "")"
        ) {
          work {
            let logs = try await json(
              "/api/containers/attempts/" + segment(entries[i]["id"] as? String ?? "") + "/logs")
            draft = (logs["entries"] as? [[String: Any]] ?? []).compactMap { $0["text"] as? String }
              .joined(separator: "\n")
          }
        }
      }
      Text(draft).textSelection(.enabled)
    case .batchGrade:
      ForEach(gradableRows) { row in
        Toggle(
          row.name,
          isOn: Binding(
            get: { batchSelection.contains(row.queue) },
            set: { on in
              if on { batchSelection.insert(row.queue) } else { batchSelection.remove(row.queue) }
            }))
      }
      TextField("Grading instructions (optional)", text: $draft, axis: .vertical)
    case .regrade:
      Text(model.review.current?.name ?? "")
      TextField("Grading instructions (optional)", text: $draft, axis: .vertical)
    case .classReport:
      ReportRows(rows: entries)
    case .containerSettings:
      Toggle("Enable container execution", isOn: $group)
      TextField("Docker image", text: $name)
      Stepper("Maximum containers: \(capacity)", value: $capacity, in: 1...16)
      Button("Test Runtime") {
        work {
          message =
            (try await json("/api/containers/test", containerConfig))["digest"] as? String
            ?? "Runtime available"
        }
      }
      Text(message)
    case .release:
      if let u = Bundle.main.url(forResource: "Credits", withExtension: "html"),
        let a = try? NSAttributedString(
          url: u, options: [.documentType: NSAttributedString.DocumentType.html],
          documentAttributes: nil)
      {
        Text(AttributedString(a)).textSelection(.enabled)
      }
    }
  }
  func pathPicker(_ label: String, folder: Bool = false) -> some View {
    HStack {
      TextField(label, text: $path)
      Button("Choose…") {
        Task { if let u = await choosePath(directory: folder) { path = u.path } }
      }
    }
  }
  var profile: [String: Any] { ["kind": driver, "location": path, "token": token] }
  var containerConfig: [String: Any] {
    ["enabled": group, "runtime": "docker", "image": name, "capacity": capacity]
  }
  func applyProfile(_ p: [String: Any]) {
    driver = p["kind"] as? String ?? "sqlite"
    path = p["location"] as? String ?? ""
    token = p["token"] as? String ?? ""
  }
  var classPath: String { "/api/classes/\(currentCourse ?? 0)" }
  func work(_ block: @escaping @MainActor () async throws -> Void) {
    busy = true
    error = ""
    Task {
      defer { busy = false }
      do { try await block() } catch { self.error = error.localizedDescription }
    }
  }
  func bytes(_ path: String, _ payload: [String: Any]? = nil) async throws -> Data {
    guard let client = model.client else { throw GraderError("Start the service.") }
    return try await client.bytes(
      path, generation: model.generation, method: payload == nil ? "GET" : "POST",
      body: payload.map { try JSONSerialization.data(withJSONObject: $0) })
  }
  func json(_ path: String, _ payload: [String: Any]? = nil) async throws -> [String: Any] {
    try JSONSerialization.jsonObject(with: await bytes(path, payload)) as? [String: Any] ?? [:]
  }
  func array(_ path: String) async throws -> [[String: Any]] {
    try JSONSerialization.jsonObject(with: await bytes(path)) as? [[String: Any]] ?? []
  }
  func load() async throws {
    switch editor {
    case .editClass:
      let c = try await json(classPath)["class"] as? [String: Any] ?? [:]
      name = c["name"] as? String ?? ""
      code = c["courseNumber"] as? String ?? ""
      term = c["term"] as? String ?? "Fall"
      year = c["year"] as? Int ?? year
    case .roster: people = try await array(classPath + "/students")
    case .directory: people = try await array("/api/students")
    case .classReport:
      entries = try await json(classPath + "/report")["rows"] as? [[String: Any]] ?? []
    case .containerSettings:
      let settings = try await json("/api/containers")["settings"] as? [String: Any] ?? [:]
      group = settings["enabled"] as? Bool ?? false
      name = settings["image"] as? String ?? ""
      capacity = settings["capacity"] as? Int ?? 1
    case .newHomework: columns = [CriterionDraft()]
    case .source, .rename, .rubric:
      guard let client = model.client else { return }
      let snap: Snapshot = try await client.get(currentPath, generation: model.generation)
      path = snap.source
      reference = snap.reference
      let h = snap.homework
      name = editor == .rename ? h.name : h.title
      homeworkID = h.id
      maximum = String(h.totalPoints)
      description = h.description
      group = h.groupWork ?? false
      columns = h.questions.map { CriterionDraft(question: $0) }
    case .bin: entries = try await array("/api/recycle-bin")
    case .exportChat: entries = try await array("/api/export/saved")
    case .containers:
      let diag = try await json("/api/containers")
      message = diag["detail"] as? String ?? diag["phase"] as? String ?? ""
      entries = diag["attempts"] as? [[String: Any]] ?? []
    default: break
    }
  }
  func save() async throws {
    guard currentBook == model.book || editor == .database else {
      throw GraderError("Reopen this edit in the original gradebook.")
    }
    switch editor {
    case .database:
      let probe = try await json("/api/database/probe", ["profile": profile])
      guard
        probe["kind"] as? String == "recognized" || (probe["kind"] as? String == "empty" && create)
      else {
        throw GraderError(
          "Choose a recognized database or confirm creation in an empty destination.")
      }
      try await model.activate(["profile": profile, "create": create])
    case .newClass, .editClass:
      try await model.action(
        editor == .newClass ? "/api/classes" : classPath,
        values: [
          "name": name, "courseNumber": code, "term": term, "year": year, "rosterPath": path,
        ], method: editor == .newClass ? "POST" : "PUT")
      try await model.refreshDatabase()
    case .newHomework, .rubric:
      guard let total = Double(maximum), total.isFinite, total > 0 else {
        throw GraderError("Enter valid final points.")
      }
      let hw: [String: Any] = [
        "id": homeworkID, "title": name, "description": description, "totalPoints": total,
        "questions": try columns.map { try $0.json() }, "groupWork": group,
      ]
      try await model.action(
        editor == .newHomework ? classPath + "/homeworks" : currentPath + "/rubric",
        values: ["homework": hw, "mode": mode, "newId": copyID],
        method: editor == .newHomework ? "POST" : "PUT")
      model.selectCourse(currentCourse)
    case .rename:
      try await model.action(currentPath + "/name", values: ["name": name], method: "PUT")
      model.selectCourse(currentCourse)
    case .classReport:
      guard let id = currentCourse, let u = await choosePath(save: true, name: "Class Grades.xlsx")
      else { return }
      try await model.action(
        "/api/export/write",
        values: ["path": u.path, "overwrite": true, "plan": ["classIds": [id]]])
    case .containerSettings:
      try await model.action(
        "/api/containers/settings", values: ["settings": containerConfig], method: "PUT")
    case .batchGrade:
      guard !batchSelection.isEmpty else { throw GraderError("Choose a submission to grade.") }
      guard model.review.session?.generation == gradeGeneration else {
        throw GraderError("The submissions changed. Reopen the selection.")
      }
      try await model.action(
        currentPath + "/grade",
        values: ["indices": batchSelection.sorted(), "regradeInstruction": draft])
    case .regrade:
      guard let index = queueIndex, index >= 0 else {
        throw GraderError("Choose a gradable submission.")
      }
      try await model.action(
        currentPath + "/grade", values: ["indices": [index], "regradeInstruction": draft])
    case .importHomework:
      try await model.action(classPath + "/homeworks/import", values: ["path": path])
      model.selectCourse(currentCourse)
    case .source:
      let result = try await json(currentPath + "/source", ["path": path, "reference": reference])
      if result["needsMatch"] as? Bool == true,
        let m = try await json(currentPath)["match"] as? [String: Any]
      {
        match = MatchDraft(data: m)
        return
      }
    case .export:
      guard let u = await choosePath(save: true, name: "Grades." + format) else { return }
      try await model.action(
        currentPath + "/export", values: ["path": u.path, "overwrite": true, "gradedOnly": group])
    default: break
    }
    dismiss()
  }
  func sendChat() async throws {
    messages.append(["role": "user", "text": draft])
    draft = ""
    var payload: [String: Any] = ["agent": agent, "model": modelName, "messages": messages]
    if editor == .exportChat {
      if let plan { payload["draft"] = plan }
      let response = try await json("/api/export/chat", payload)
      plan = response["plan"] as? [String: Any] ?? plan
      messages.append(["role": "assistant", "text": response["message"] as? String ?? ""])
    } else {
      payload["context"] = model.review.session?.homework.name ?? ""
      guard let client = model.client else { return }
      messages.append(["role": "assistant", "text": ""])
      try await client.chat(
        body: JSONSerialization.data(withJSONObject: payload), generation: model.generation
      ) { type, text in
        await MainActor.run {
          if type == "done" { messages[messages.count - 1]["text"] = text }
          if type == "delta" { messages[messages.count - 1]["text", default: ""] += text }
        }
      }
    }
  }
}
private struct NativeReport: Identifiable {
  let id = UUID()
  let rows: [[String: Any]]
}
private struct ReportRows: View {
  let rows: [[String: Any]]
  var body: some View {
    if rows.isEmpty { Text("No matching students") }
    ForEach(rows.indices, id: \.self) { index in
      let row = rows[index]
      let student = row["student"] as? [String: Any] ?? [:]
      let homework = row["homework"] as? [String: Any]
      HStack {
        Text(student["displayId"] as? String ?? "")
        Text(student["name"] as? String ?? "")
        Spacer()
        if let homework {
          Text(homework["title"] as? String ?? "")
          let score = (row["score"] as? NSNumber)?.stringValue ?? "—"
          let maximum = (row["max"] as? NSNumber)?.stringValue ?? ""
          Text("\(score) / \(maximum)")
        }
      }.accessibilityElement(children: .combine)
    }
  }
}
private struct ReportSheet: View {
  let report: NativeReport
  @Environment(\.dismiss) var dismiss
  var body: some View {
    VStack(alignment: .leading) {
      Text("Export Preview").font(.title2)
      List { ReportRows(rows: report.rows) }
      HStack {
        Spacer()
        Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
      }
    }.padding().frame(minWidth: 510, minHeight: 440).frame(maxHeight: .infinity)
  }
}
private struct CriterionOption: Identifiable {
  let id = UUID()
  var text: String
}
private struct CriterionDraft: Identifiable {
  let id = UUID()
  var title = "", prompt = "", points = "10", answer = ""
  var options: [CriterionOption] = []
  var children: [CriterionDraft] = []
  init(question: Question? = nil) {
    if let q = question {
      title = q.title
      prompt = q.description
      points = String(q.totalPoints)
      answer = q.answer ?? ""
      options = (q.options ?? []).map { CriterionOption(text: $0) }
      children = (q.questions ?? []).map { CriterionDraft(question: $0) }
    }
  }
  func json() throws -> [String: Any] {
    guard let n = Double(points), n.isFinite, n >= 0 else {
      throw GraderError("Enter valid criterion points.")
    }
    return [
      "title": title, "description": prompt, "totalPoints": n, "answer": answer,
      "options": options.map(\.text), "questions": try children.map { try $0.json() },
    ]
  }
}
extension Array where Element: Identifiable {
  fileprivate mutating func store(_ entry: Element) {
    if let i = firstIndex(where: { $0.id == entry.id }) { self[i] = entry } else { append(entry) }
  }
}
private struct RowActions: View {
  let index: Int, count: Int
  let move: (Int) -> Void, remove: () -> Void
  var body: some View {
    HStack {
      Button {
        move(-1)
      } label: {
        Label("Move up", systemImage: "arrow.up")
      }.disabled(index == 0)
      Button {
        move(1)
      } label: {
        Label("Move down", systemImage: "arrow.down")
      }.disabled(index + 1 == count)
      Button(role: .destructive, action: remove) { Label("Remove", systemImage: "minus.circle") }
    }.labelStyle(.iconOnly).buttonStyle(.borderless)
  }
}
private struct CriterionList: View {
  @Binding var items: [CriterionDraft]
  let edit: (CriterionDraft) -> Void
  var body: some View {
    ForEach(Array(items.enumerated()), id: \.element.id) { i, item in
      HStack {
        Button(item.title.isEmpty ? "Untitled criterion" : item.title) { edit(item) }
        Spacer()
        Text(item.points + " pts")
        RowActions(
          index: i, count: items.count, move: { items.swapAt(i, i + $0) },
          remove: { items.removeAll { $0.id == item.id } })
      }
    }
    Button("Add Criterion…") { edit(CriterionDraft()) }
  }
}
private struct CriterionSheet: View {
  @State var draft: CriterionDraft
  let save: (CriterionDraft) -> Void
  @State private var child: CriterionDraft?
  @State private var error = ""
  @Environment(\.dismiss) var dismiss
  var body: some View {
    VStack(alignment: .leading) {
      Text("Edit Criterion").font(.title2)
      Form {
        TextField("Title", text: $draft.title)
        TextField("Prompt", text: $draft.prompt, axis: .vertical)
        TextField("Points", text: $draft.points)
        TextField("Answer", text: $draft.answer, axis: .vertical)
        Section("Options") {
          ForEach($draft.options) { $option in
            if let i = draft.options.firstIndex(where: { $0.id == option.id }) {
              HStack {
                TextField("Option \(i+1)", text: $option.text, axis: .vertical)
                RowActions(
                  index: i, count: draft.options.count, move: { draft.options.swapAt(i, i + $0) },
                  remove: { draft.options.removeAll { $0.id == option.id } })
              }
            }
          }
          Button("Add Option") { draft.options.append(CriterionOption(text: "")) }
        }
        Section("Subquestions") { CriterionList(items: $draft.children) { child = $0 } }
      }.formStyle(.grouped)
      if !error.isEmpty { Text(error).foregroundStyle(.red) }
      HStack {
        Spacer()
        Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        Button("Done") {
          do {
            _ = try draft.json()
            save(draft)
            dismiss()
          } catch { self.error = error.localizedDescription }
        }.keyboardShortcut(.defaultAction)
      }
    }.padding().frame(minWidth: 480, minHeight: 480).frame(maxHeight: .infinity)
      .sheet(item: $child) { item in CriterionSheet(draft: item) { draft.children.store($0) } }
  }
}
private struct StudentEdit: Identifiable {
  let id = UUID()
  let values: [String: Any]
}
private struct StudentSheet: View {
  @ObservedObject var model: Workspace
  let original: [String: Any], onSave: () -> Void
  @State private var fields: [String: String] = [:]
  @State private var history: [String] = []
  @State private var impact: [String: Int] = [:]
  @State private var error = ""
  @State private var delete = false
  @State private var busy = false
  @Environment(\.dismiss) var dismiss
  var body: some View {
    VStack(alignment: .leading) {
      Text("Edit Student").font(.title2)
      Form {
        ForEach(
          [
            ("studentId", "Student ID"), ("name", "Name"), ("firstName", "First name"),
            ("lastName", "Last name"), ("email", "Email"),
          ], id: \.0
        ) { k, label in
          TextField(label, text: Binding(get: { fields[k] ?? "" }, set: { fields[k] = $0 }))
        }
        if !history.isEmpty {
          Section("Grade History") { ForEach(history.indices, id: \.self) { Text(history[$0]) } }
        }
      }.formStyle(.grouped)
      Text(error)
      HStack {
        Button("Delete…", role: .destructive) {
          Task {
            do {
              guard let client = model.client else { return }
              impact = try await client.get(studentPath + "/impact", generation: model.generation)
              delete = true
            } catch { self.error = error.localizedDescription }
          }
        }
        Spacer()
        Button("Cancel") { dismiss() }
        Button("Save") { save(false) }
      }
    }.padding().frame(minWidth: 420, minHeight: 390).frame(maxHeight: .infinity).onAppear {
      fields = original.compactMapValues { $0 as? String }
    }
    .overlay {
      if busy { ProgressView("Updating student…").padding().background(.regularMaterial) }
    }
    .alert("Delete Student?", isPresented: $delete) {
      Button("Delete", role: .destructive) { save(true) }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("This affects \(impact["classes"] ?? 0) classes and \(impact["grades"] ?? 0) grades.")
    }
    .task {
      do {
        guard let client = model.client else { return }
        let rows =
          try JSONSerialization.jsonObject(
            with: await client.bytes(studentPath + "/history", generation: model.generation))
          as? [[String: Any]] ?? []
        history = rows.map {
          let homework = $0["homework"] as? [String: Any]
          let record = $0["record"] as? [String: Any]
          return
            "\(homework?["name"] ?? "") · \(record?["final"] ?? "") / \(homework?["totalPoints"] ?? "")"
        }
      } catch { self.error = error.localizedDescription }
    }
  }
  var studentPath: String { "/api/students/" + segment(original["studentId"] as? String ?? "") }
  func save(_ remove: Bool) {
    busy = true
    Task {
      defer { busy = false }
      do {
        let route = "/api/students/" + segment(original["studentId"] as? String ?? "")
        if remove {
          try await model.action(route + "/delete", values: impact, delete: true)
        } else {
          try await model.action(
            route, values: ["original": original, "student": fields], method: "PUT")
        }
        onSave()
        dismiss()
      } catch { self.error = error.localizedDescription }
    }
  }
}
private struct MatchDraft: Identifiable {
  let id = UUID()
  let data: [String: Any]
}
private struct MatchSheet: View {
  @ObservedObject var model: Workspace
  let route: String, match: MatchDraft, onSave: () -> Void
  @State private var matches: [String: Int] = [:]
  @State private var error = ""
  @Environment(\.dismiss) var dismiss
  var body: some View {
    Form {
      Text("Match Submissions").font(.title2)
      ForEach((match.data["unresolved"] as? [[String: String]] ?? []).indices, id: \.self) { i in
        let u = (match.data["unresolved"] as! [[String: String]])[i]
        let id = u["studentId"] ?? ""
        Picker(
          u["name"] ?? id, selection: Binding(get: { matches[id] ?? -1 }, set: { matches[id] = $0 })
        ) {
          Text("Unmatched").tag(-1)
          ForEach(
            Array((match.data["members"] as? [[String: String]] ?? []).enumerated()), id: \.offset
          ) { i, m in Text(m["name"] ?? "").tag(i) }
        }
      }
      Text(error)
      Button("Save Matches") {
        Task {
          do {
            try await model.action(route + "/source/confirm", values: ["matches": matches])
            dismiss()
            onSave()
          } catch { self.error = error.localizedDescription }
        }
      }
    }.padding().frame(minWidth: 430, minHeight: 390).onAppear {
      matches = match.data["matches"] as? [String: Int] ?? [:]
    }
  }
}
struct SettingsView: View {
  @ObservedObject var model: Workspace
  @EnvironmentObject var lifecycle: Lifecycle
  @State private var name = ""
  @State private var concurrency = 3
  @State private var enabled = false
  @State private var port = 7421
  @State private var status = ""
  @State private var busy = false
  var body: some View {
    Form {
      TextField("Grading model", text: $name)
      Stepper("Parallel submissions: \(concurrency)", value: $concurrency, in: 1...32)
      Toggle("Gradebook MCP server", isOn: $enabled)
      TextField("MCP port", value: $port, format: .number.grouping(.never))
      Button("Save Settings") {
        Task {
          busy = true
          defer { busy = false }
          do {
            try await model.action(
              "/api/settings", values: ["model": name, "concurrency": concurrency], method: "PUT")
            try await model.action(
              "/api/mcp", values: ["enabled": enabled, "port": port], method: "PUT")
            status = "Settings saved"
          } catch { status = error.localizedDescription }
        }
      }
      Button("Check for Updates…") { lifecycle.checkUpdates() }
      Text(lifecycle.updateStatus)
    }.formStyle(.grouped).frame(width: 470, height: 340).task {
      if let client = model.client,
        let data = try? await client.bytes("/api/settings", generation: model.generation),
        let p = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
      {
        name = p["model"] as? String ?? ""
        concurrency = p["concurrency"] as? Int ?? 3
        if let m = p["mcp"] as? [String: Any] {
          enabled = m["enabled"] as? Bool ?? false
          port = m["port"] as? Int ?? 7421
        }
      }
    }
    .overlay { if busy { ProgressView("Saving settings…").padding().background(.regularMaterial) } }
    .alert(
      "Settings", isPresented: Binding(get: { !status.isEmpty }, set: { if !$0 { status = "" } })
    ) {
      Button("OK") { status = "" }
    } message: {
      Text(status)
    }
  }
}
