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
  /// Every worksheet, laid out as written to files. Absent in chats saved before workbooks.
  package let sheets: [MarksGrid]?

  package init(rosterOnly: Bool, rows: [Entry], sheets: [MarksGrid]? = nil) {
    self.rosterOnly = rosterOnly
    self.rows = rows
    self.sheets = sheets
  }

  /// Whether any sheet differs from the standard columns, or there are several sheets.
  package var isCustom: Bool {
    guard let sheets else { return false }
    return sheets.count > 1 || sheets.contains(where: \.custom)
  }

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

/// One worksheet: its column titles and cells, plus the rows behind them for statistics.
package struct MarksGrid: Codable, Identifiable {
  package enum Cell: Codable, Hashable {
    case number(Double)
    case text(String)

    package init(from decoder: Decoder) throws {
      let container = try decoder.singleValueContainer()
      if let number = try? container.decode(Double.self) {
        self = .number(number)
      } else {
        self = .text((try? container.decode(String.self)) ?? "")
      }
    }

    package func encode(to encoder: Encoder) throws {
      var container = encoder.singleValueContainer()
      switch self {
      case .number(let value): try container.encode(value)
      case .text(let value): try container.encode(value)
      }
    }

    package var text: String {
      switch self {
      // Years and IDs read better without digit grouping.
      case .number(let value): return value.formatted(.number.grouping(.never).precision(.fractionLength(0...2)))
      case .text(let value): return value
      }
    }
    package var isNumber: Bool {
      if case .number = self { return true }
      return false
    }
  }

  package let name: String
  package let rosterOnly: Bool
  package let custom: Bool
  package let columns: [String]
  package let cells: [[Cell]]
  package let rows: [MarksReport.Entry]
  package let csv: Data?

  package var id: String { name }
  package var report: MarksReport { MarksReport(rosterOnly: rosterOnly, rows: rows) }

  /// Row indices whose cells contain the query.
  package func matching(_ query: String) -> [Int] {
    let query = query.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !query.isEmpty else { return Array(cells.indices) }
    return cells.indices.filter { index in
      cells[index].contains { $0.text.localizedCaseInsensitiveContains(query) }
    }
  }

  /// Approximate column widths in points, from the longest text in each column.
  package func widths(character: Double = 7, minimum: Double = 64, maximum: Double = 260) -> [Double] {
    columns.indices.map { column in
      let longest = cells.prefix(200).reduce(columns[column].count) { longest, row in
        column < row.count ? max(longest, row[column].text.count) : longest
      }
      return min(maximum, max(minimum, Double(longest) * character + 20))
    }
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
