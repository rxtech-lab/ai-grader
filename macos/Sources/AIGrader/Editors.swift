import AppKit
import GraderKit
import SwiftUI

@MainActor func choosePath(save: Bool = false, directory: Bool = false, name: String = "") async
  -> URL? {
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
  return await withCheckedContinuation { continuation in
    panel.beginSheetModal(for: window) { continuation.resume(returning: $0 == .OK ? panel.url : nil) }
  }
}

struct EditorView: View {
  @ObservedObject var model: Workspace
  let editor: Editor
  let onAcknowledge: () -> Void
  @Environment(\.dismiss) var dismiss
  @State var name = ""
  @State var path = ""
  @State var reference = ""
  @State var identifyGroups = false
  @State var driver = "sqlite"
  @State var token = ""
  @State var code = ""
  @State var term = "Fall"
  @State var year = Calendar.current.component(.year, from: Date())
  @State var draft = ""
  @State var message = ""
  @State var format = "csv"
  @State var catalogError = ""
  @State var mode = "update"
  @State var copyID = ""
  @State var group = false
  @State var create = false
  @State var busy = false
  @State var progress = ""
  @State var reset = false
  @State var tested = ""
  @State var people: [[String: Any]] = []
  @State var entries: [[String: Any]] = []
  @State var composing = false
  @State var recipe: MarksTable?
  @State var exporting = false
  @State var savedExport: URL?
  @State var error = ""
  @State var editingStudent: StudentEdit?
  @State var enrollmentRemoval: EnrollmentRemoval?
  @State var match: MatchDraft?
  @State var columns: [CriterionDraft] = []
  @State var editingCriterion: CriterionDraft?
  @State var openTable: MarksTable?
  @State var failedTool: ToolCall?
  @State var maximum = "10"
  @State var homeworkID = ""
  @State var description = ""
  @State var currentPath = ""
  @State var currentBook = ""
  @State var currentCourse: Int?
  @State var reviewers = ReviewPanel()
  @State var reviewerLoaded = false
  @State var reviewSaved = false
  @State var gradingRow: Row?
  @State var gradingSubmission: Handin?
  @State var batchSelection: Set<Int> = []
  @State var gradeGeneration: Int?
  @State var filter = ""
  var gradableRows: [Row] {
    var seen = Set<Int>()
    return (model.review.session?.rows ?? []).filter {
      $0.queue >= 0 && seen.insert($0.queue).inserted
    }
  }
  @State var containerRuntime = "docker"
  var isChat: Bool { editor == .assistant }
  private var hasReviewerSettings: Bool {
    [.regrade, .reviewGrading, .batchGrade, .gradePending].contains(editor)
  }

  @ViewBuilder var body: some View {
    if editor == .release {
      ReleaseNotesView {
        onAcknowledge()
        dismiss()
      }
      .sheetFrame(width: 560, height: 620)
    } else if isChat {
      chatWindow
    } else {
      editorBody
    }
  }

  private var gradingTitle: String? {
    if editor == .gradePending && model.review.session?.homework.groupWork == true {
      return "Grade All Pending Groups"
    }
    guard editor == .regrade, let row = gradingRow ?? model.review.current,
      model.review.group(containing: row.id) != nil else { return nil }
    return model.review.isRegrade(row) ? "Regrade Group" : "Grade Group"
  }

  var editorBody: some View {
    NavigationStack {
      Form {
        fields
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .navigationTitle(gradingTitle ?? editor.rawValue)
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Close") { dismiss() }
          .keyboardShortcut(.cancelAction)
        }
        if let label = saveLabel {
          ToolbarItem(placement: .confirmationAction) {
            Button(label) { work { try await save() } }
              .disabled(hasReviewerSettings && !reviewerLoaded)
              .keyboardShortcut(.defaultAction)
          }
        }
      }
    }
    .sheetFrame()
    .disabled(busy && !model.waiting)
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: progress).padding(.top, 14) }
    }
    .animation(.smooth(duration: 0.2), value: busy)
    .task {
      currentPath = model.activeRoute
      currentBook = model.book
      currentCourse = model.course
      if editor == .regrade || editor == .reviewGrading, let row = model.review.current {
        reviewSaved = editor == .reviewGrading && model.review.hasSavedGrades(row)
        gradingRow = row
        gradingSubmission = model.review.session?.submissions?.first { $0.index == row.queue }
      }
      gradeGeneration = model.review.session?.generation
      do {
        if hasReviewerSettings {
          try await loadReviewer()
        } else {
          try await load()
        }
      } catch { self.error = error.localizedDescription }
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
    .confirmEnrollmentRemoval($enrollmentRemoval) { target in
      work("Removing student…") {
        try await target.remove(from: model)
        try await load()
      }
    }
    .sheet(item: $editingStudent) {
      StudentSheet(model: model, original: $0.values, classID: $0.classID, onSave: { work { try await load() } })
    }
    .sheet(item: $editingCriterion) { item in
      CriterionSheet(draft: item) { columns.store($0) }
    }
    .sheet(item: $match) {
      MatchSheet(model: model, route: currentPath, match: $0) {
        if editor == .regrade || editor == .reviewGrading {
          work { try await save() }
        } else {
          dismiss()
        }
      }
    }
  }
  var saveLabel: String? {
    switch editor {
    case .database: return model.state?.unlocked == true ? "Save and Use" : nil
    case .newClass, .newHomework: return "Create"
    case .editClass, .rubric, .rename: return "Save"
    case .reviewGrading: return reviewSaved ? "Review Grades" : "Grade and Review"
    case .regrade: return gradingTitle ?? "Grade"
    case .batchGrade, .gradePending: return "Grade"
    case .source: return group && identifyGroups ? "Identify Groups" : "Import"
    case .importHomework: return "Import"
    case .export, .classReport: return "Export…"
    default: return nil
    }
  }

}

// MARK: Form content
extension EditorView {

  @ViewBuilder var fields: some View {
    switch editor {
    case .database: databaseFields
    case .newClass, .editClass:
      Section("Class") {
        TextField("Class name", text: $name, prompt: Text("Introduction to Proofs"))
        TextField("Course number", text: $code, prompt: Text("MATH 101"))
      }
      Section("Schedule") {
        Picker("Term", selection: $term) {
          ForEach(["Fall", "Spring", "Summer", "Winter"], id: \.self) { Text($0) }
        }
        TextField("Year", value: $year, format: .number.grouping(.never))
      }
      if editor == .newClass {
        Section {
          pathPicker("Roster CSV")
        } header: {
          Text("Roster")
        } footer: {
          Text("Optional. Import a CSV of students now or later from the class roster.")
        }
      }
    case .roster, .directory: peopleFields
    case .newHomework, .rubric: rubricFields
    case .rename:
      Section { TextField("Homework name", text: $name) }
    case .importHomework:
      Section {
        pathPicker("Homework rubric file")
      } footer: {
        Text("Choose a homework rubric exported from AI Grader.")
      }
    case .source:
      Section {
        pathPicker("Submission folder", folder: true)
        LabeledContent("Or an archive") {
          Button("Choose Archive or File…") {
            Task { if let url = await choosePath() { path = url.path } }
          }
        }
      } header: {
        Text("Submissions")
      } footer: {
        Text("Pick a folder of hand-ins, or a single archive or file.")
      }
      if group {
        groupReferenceFields
      } else {
        Section {
          TextField("Optional reference", text: $reference, prompt: Text("Answer key or notes"))
        } header: {
          Text("Reference")
        }
      }
    case .export:
      Section {
        Picker("Format", selection: $format) {
          Text("CSV").tag("csv")
          Text("Excel").tag("xlsx")
        }
        .pickerStyle(.segmented)
        Toggle("Graded students only", isOn: $group)
      } footer: {
        Text("You’ll choose where to save the file next.")
      }
    case .assistant: EmptyView()
    case .bin: binFields
    case .containers: containerFields
    case .batchGrade:
      batchFields
    case .gradePending:
      instructions
    case .regrade, .reviewGrading:
      Section {
        if let row = gradingRow {
          if let team = model.review.group(containing: row.id) {
            GroupLabel(team: team, review: model.review)
            Text(reviewSaved ? "Reviewing replaces saved scores and feedback for all group members."
              : "Grading the shared submission replaces scores and feedback for all group members.")
              .foregroundStyle(.secondary)
          } else {
            HStack(spacing: 12) {
              Monogram(name: row.name, group: row.kind == "group", size: 36)
              VStack(alignment: .leading) {
                Text(row.name).font(.headline)
                Text(row.displayId).font(.caption).foregroundStyle(.secondary)
              }
            }
          }
        }
      }
      instructions
    case .classReport:
      Section("Students") { ReportRows(rows: entries) }
    case .release:
      EmptyView()
    }
  }
}
