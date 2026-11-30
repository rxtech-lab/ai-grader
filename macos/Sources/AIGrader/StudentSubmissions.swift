import GraderKit
import SwiftUI

struct StudentSubmission: Decodable {
  struct Result: Decodable {
    let final: Double
    let grades: [Grade]
  }
  let homework: Homework
  let record: Result
  var scoreText: String { "\(record.final.formatted()) / \(homework.totalPoints.formatted())" }
}

extension Client {
  func studentSubmissions(_ id: String, generation: String) async throws -> [StudentSubmission] {
    try await get("/api/students/" + segment(id) + "/history", generation: generation)
  }
}

struct StudentSubmissionsSheet: View {
  @ObservedObject var model: Workspace
  let student: Row
  let open: (Homework) -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var entries: [StudentSubmission]?
  @State private var error: String?

  var body: some View {
    NavigationStack {
      Group {
        if let error {
          ContentUnavailableView("Couldn’t Load Submissions", systemImage: "exclamationmark.triangle",
                                 description: Text(error))
        } else if let entries, entries.isEmpty {
          ContentUnavailableView("No Submissions Yet", systemImage: "doc.on.doc")
        } else if let entries {
          List(entries, id: \.homework.route) { entry in
            Button { open(entry.homework) } label: {
              HStack {
                VStack(alignment: .leading) {
                  Text(entry.homework.name)
                  if let course = model.courses.first(where: { $0.id == entry.homework.classId }) {
                    Text(course.label).font(.caption).foregroundStyle(.secondary)
                  }
                }
                Spacer()
                Text(entry.record.grades.isEmpty ? "Ungraded" : entry.scoreText)
                  .foregroundStyle(.secondary).monospacedDigit()
                Image(systemName: "chevron.right").foregroundStyle(.tertiary)
              }
              .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
          }
        } else {
          ProgressView("Loading submissions…")
        }
      }
      .frame(maxWidth: .infinity, maxHeight: .infinity)
      .navigationTitle("\(student.name) · Submissions")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
        }
      }
    }
    .sheetFrame(width: 520, height: 560)
    .task(id: model.generation) {
      entries = nil
      error = nil
      do {
        guard let client = model.client else { throw GraderError("The gradebook is disconnected.") }
        let history = try await client.studentSubmissions(student.id, generation: model.generation)
        try Task.checkCancellation()
        entries = history
      } catch {
        if !Task.isCancelled { self.error = error.localizedDescription }
      }
    }
  }
}
