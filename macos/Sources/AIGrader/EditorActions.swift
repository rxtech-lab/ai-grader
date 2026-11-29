import AppKit
import GraderKit
import SwiftUI

extension EditorView {
  var profile: [String: Any] { ["kind": driver, "location": path, "token": token] }
  var containerConfig: [String: Any] {
    ["enabled": group, "runtime": "docker", "image": name, "capacity": capacity]
  }
  func applyProfile(_ stored: [String: Any]) {
    driver = stored["kind"] as? String ?? "sqlite"
    path = stored["location"] as? String ?? ""
    token = stored["token"] as? String ?? ""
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
    case .editClass: try await loadClass()
    case .roster: people = try await array(classPath + "/students")
    case .directory: people = try await array("/api/students")
    case .classReport:
      entries = try await json(classPath + "/report")["rows"] as? [[String: Any]] ?? []
    case .containerSettings, .containers: try await loadContainers()
    case .newHomework: columns = [CriterionDraft()]
    case .source, .rename, .rubric: try await loadHomework()
    case .bin: entries = try await array("/api/recycle-bin")
    case .exportChat: entries = try await array("/api/export/saved")
    default: break
    }
  }
  private func loadClass() async throws {
    let course = try await json(classPath)["class"] as? [String: Any] ?? [:]
    name = course["name"] as? String ?? ""
    code = course["courseNumber"] as? String ?? ""
    term = course["term"] as? String ?? "Fall"
    year = course["year"] as? Int ?? year
  }
  private func loadContainers() async throws {
    let diagnostics = try await json("/api/containers")
    if editor == .containers {
      message = diagnostics["detail"] as? String ?? diagnostics["phase"] as? String ?? ""
      entries = diagnostics["attempts"] as? [[String: Any]] ?? []
      return
    }
    let settings = diagnostics["settings"] as? [String: Any] ?? [:]
    group = settings["enabled"] as? Bool ?? false
    name = settings["image"] as? String ?? ""
    capacity = settings["capacity"] as? Int ?? 1
  }
  private func loadHomework() async throws {
    guard let client = model.client else { return }
    let snap: Snapshot = try await client.get(currentPath, generation: model.generation)
    path = snap.source
    reference = snap.reference
    let homework = snap.homework
    name = editor == .rename ? homework.name : homework.title
    homeworkID = homework.id
    maximum = String(homework.totalPoints)
    description = homework.description
    group = homework.groupWork ?? false
    columns = homework.questions.map { CriterionDraft(question: $0) }
  }

  func save() async throws {
    guard currentBook == model.book || editor == .database else {
      throw GraderError("Reopen this edit in the original gradebook.")
    }
    let finished: Bool
    switch editor {
    case .database:
      try await saveDatabase()
      finished = true
    case .newClass, .editClass, .newHomework, .rubric, .rename, .importHomework:
      try await saveCatalog()
      finished = true
    case .regrade, .batchGrade:
      try await queueGrading()
      finished = true
    case .source, .export, .classReport, .containerSettings:
      finished = try await saveFiles()
    default:
      finished = true
    }
    if finished { dismiss() }
  }
  private func saveDatabase() async throws {
    let probe = try await json("/api/database/probe", ["profile": profile])
    let kind = probe["kind"] as? String
    guard kind == "recognized" || (kind == "empty" && create) else {
      throw GraderError(
        "Choose a recognized database or confirm creation in an empty destination.")
    }
    try await model.activate(["profile": profile, "create": create])
  }
  private func saveCatalog() async throws {
    switch editor {
    case .newClass, .editClass:
      try await model.action(
        editor == .newClass ? "/api/classes" : classPath,
        values: [
          "name": name, "courseNumber": code, "term": term, "year": year, "rosterPath": path
        ], method: editor == .newClass ? "POST" : "PUT")
      try await model.refreshDatabase()
      return
    case .newHomework, .rubric:
      try await saveRubric()
    case .rename:
      try await model.action(currentPath + "/name", values: ["name": name], method: "PUT")
    default:
      try await model.action(classPath + "/homeworks/import", values: ["path": path])
    }
    model.selectCourse(currentCourse)
  }
  private func saveRubric() async throws {
    guard let total = Double(maximum), total.isFinite, total > 0 else {
      throw GraderError("Enter valid final points.")
    }
    let homework: [String: Any] = [
      "id": homeworkID, "title": name, "description": description, "totalPoints": total,
      "questions": try columns.map { try $0.json() }, "groupWork": group
    ]
    try await model.action(
      editor == .newHomework ? classPath + "/homeworks" : currentPath + "/rubric",
      values: ["homework": homework, "mode": mode, "newId": copyID],
      method: editor == .newHomework ? "POST" : "PUT")
  }
  private func queueGrading() async throws {
    let indices: [Int]
    if editor == .batchGrade {
      guard !batchSelection.isEmpty else { throw GraderError("Choose a submission to grade.") }
      guard model.review.session?.generation == gradeGeneration else {
        throw GraderError("The submissions changed. Reopen the selection.")
      }
      indices = batchSelection.sorted()
    } else {
      guard let index = queueIndex, index >= 0 else {
        throw GraderError("Choose a gradable submission.")
      }
      indices = [index]
    }
    try await model.action(
      currentPath + "/grade", values: ["indices": indices, "regradeInstruction": draft])
  }
  /// Returns false when the user cancels a save panel or must match submissions first.
  private func saveFiles() async throws -> Bool {
    switch editor {
    case .classReport:
      guard let id = currentCourse,
        let url = await choosePath(save: true, name: "Class Grades.xlsx") else { return false }
      try await model.action(
        "/api/export/write",
        values: ["path": url.path, "overwrite": true, "plan": ["classIds": [id]]])
    case .containerSettings:
      try await model.action(
        "/api/containers/settings", values: ["settings": containerConfig], method: "PUT")
    case .source:
      let result = try await json(currentPath + "/source", ["path": path, "reference": reference])
      if result["needsMatch"] as? Bool == true,
        let pending = try await json(currentPath)["match"] as? [String: Any] {
        match = MatchDraft(data: pending)
        return false
      }
    default:
      guard let url = await choosePath(save: true, name: "Grades." + format) else { return false }
      try await model.action(
        currentPath + "/export",
        values: ["path": url.path, "overwrite": true, "gradedOnly": group])
    }
    return true
  }
}
