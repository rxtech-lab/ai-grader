import GraderKit
import SwiftUI

struct EnrollmentRemoval {
  let classID: Int
  let studentID, name, generation: String

  @MainActor func remove(from model: Workspace) async throws {
    guard model.generation == generation else {
      throw GraderError("The gradebook changed. Reopen the student menu.")
    }
    let rows = model.review.session?.rows ?? []
    if model.review.session?.homework.classId == classID,
      let row = rows.first(where: { $0.rosterStudent?["studentId"] == studentID }),
      model.drafts.keys.contains(where: {
        $0.book == model.book && $0.route == model.activeRoute && $0.row == row.id
      }) {
      throw GraderError("Finish editing this student’s grades before removing them.")
    }
    try await model.action(
      "/api/classes/\(classID)/students/" + segment(studentID) + "/delete",
      values: ["name": name], delete: true)
  }
}

extension View {
  func confirmEnrollmentRemoval(
    _ target: Binding<EnrollmentRemoval?>, remove: @escaping (EnrollmentRemoval) -> Void
  ) -> some View {
    alert(
      "Remove Student from Class?",
      isPresented: Binding(get: { target.wrappedValue != nil }, set: { if !$0 { target.wrappedValue = nil } }),
      presenting: target.wrappedValue
    ) { student in
      Button("Remove from Class", role: .destructive) { remove(student) }
      Button("Cancel", role: .cancel) {}
    } message: { student in
      Text("""
        This hides \(student.name)’s roster entry, submissions and grades in this class. \
        Other classes are unaffected. Restore the enrollment from the Recycle Bin.
        """)
    }
  }
}
