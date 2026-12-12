import Foundation

/// Student marks or a roster returned by `POST /api/export/preview`.
package struct MarksReport: Codable {
  package struct Entry: Codable, Identifiable {
    package let course: Course
    package let student: Student
    package let homework: Assignment?
    package let score: Double?
    package let max: Double
    package let complete: Bool

    package var id: String { "\(course.id)/\(homework?.id ?? "")/\(student.studentId)" }
    package var name: String { student.name }
    package var displayId: String { student.displayId }
    package var email: String { student.email ?? "" }
    package var courseLabel: String { course.label }
    package var homeworkTitle: String { homework?.title ?? "" }
    /// The share of the maximum earned, or nil when there is no score to compare.
    package var fraction: Double? {
      guard let score, max > 0 else { return nil }
      return score / max
    }
    /// Orders ungraded rows below a score of zero.
    package var rank: Double { fraction ?? -1 }
    package var status: String {
      if score == nil { return "Ungraded" }
      return complete ? "Graded" : "Partial"
    }
  }

  package let rosterOnly: Bool
  package let rows: [Entry]

  package var studentCount: Int { Set(rows.map(\.student.studentId)).count }
  package var homeworkTitles: [String] { unique(rows.compactMap { $0.homework?.title }) }
  package var courseLabels: [String] { unique(rows.map(\.course.label)) }
  package var summary: MarksSummary? { MarksSummary(rows) }

  /// The number of students and the homework or class they belong to.
  package func subtitle(withCourse: Bool = false) -> String {
    let count = studentCount
    var parts = ["\(count) \(count == 1 ? "student" : "students")"]
    let titles = homeworkTitles
    if titles.count == 1 {
      parts.append(titles[0])
    } else if titles.count > 1 {
      parts.append("\(titles.count) homework assignments")
    }
    let courses = courseLabels
    if courses.count > 1 {
      parts.append("\(courses.count) classes")
    } else if withCourse || titles.isEmpty {
      parts += courses
    }
    return parts.joined(separator: " · ")
  }

  package func matching(_ query: String) -> [Entry] {
    let query = query.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !query.isEmpty else { return rows }
    return rows.filter { row in
      [row.name, row.displayId, row.email, row.homeworkTitle, row.status].contains {
        $0.localizedCaseInsensitiveContains(query)
      }
    }
  }

  private func unique(_ values: [String]) -> [String] {
    var seen = Set<String>()
    return values.filter { seen.insert($0).inserted }
  }
}

extension MarksReport.Entry {
  package struct Student: Codable {
    package let studentId, name, displayId: String
    package let email: String?
  }
  package struct Assignment: Codable {
    package let id, title: String
  }
  private enum CodingKeys: String, CodingKey {
    case course = "class"
    case student, homework, score, max, complete
  }
}

/// Statistics for the scored rows of a report, in marks when every row shares a maximum.
package struct MarksSummary {
  package let scored, fullMarks: Int
  package let average, lowest, highest: String
  /// Whether the scores differ, so the statistics add something to the rows.
  package let varies: Bool

  package init?(_ rows: [MarksReport.Entry]) {
    let scored = rows.filter { $0.fraction != nil }
    let fractions = scored.compactMap(\.fraction)
    guard let low = fractions.min(), let high = fractions.max(), let first = scored.first else { return nil }
    let shared = scored.allSatisfy { $0.max == first.max } ? first.max : nil
    func text(_ fraction: Double) -> String {
      if let shared { return (fraction * shared).markText }
      return fraction.formatted(.percent.precision(.fractionLength(0...1)))
    }
    self.scored = scored.count
    fullMarks = fractions.filter { $0 >= 1 }.count
    average = text(fractions.reduce(0, +) / Double(fractions.count))
    varies = low < high
    lowest = text(low)
    highest = text(high)
  }
}

extension Double {
  /// A mark with at most two decimals.
  package var markText: String { formatted(.number.precision(.fractionLength(0...2))) }
}
