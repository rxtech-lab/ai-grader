import CoreGraphics
import Foundation

package struct Course: Codable, Identifiable, Hashable {
  package let id: Int
  package let name, label: String
}
package struct Catalog: Decodable {
  package let classes: [Course]
  package let legacy: [Homework]
}
package struct CourseDetail: Decodable {
  package struct Entry: Decodable { package let homework: Homework }
  package let homeworks: [Entry]
}
package struct Question: Codable, Hashable {
  package var title, description: String
  package var totalPoints: Double
  package var options: [String]?
  package var answer: String?
  package var questions: [Question]?
}
package struct Homework: Codable, Identifiable, Hashable {
  package let id, title, description, name: String
  package let totalPoints: Double
  package let groupWork: Bool?
  package let classId: Int
  package let questions: [Question]
  package var route: String { "/api/classes/\(classId)/homeworks/" + segment(id) }
}
package func segment(_ id: String) -> String {
  id.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? ""
}
package struct Row: Decodable, Identifiable, Equatable {
  package let id, name, displayId, kind: String
  package let record, submission, queue: Int
  package var rosterStudent: [String: String]?
  package var reviewAttempts: [SubmissionAttempt]?
}
package struct Bounds: Codable, Equatable {
  package let left, top, right, bottom: Double
  package init(left: Double, top: Double, right: Double, bottom: Double) {
    self.left = left
    self.top = top
    self.right = right
    self.bottom = bottom
  }
  package func pdfRect(crop: CGRect, rotation: Int) -> CGRect {
    let angle = (rotation % 360 + 360) % 360
    func point(_ across: Double, _ down: Double) -> CGPoint {
      switch angle {
      case 90: return CGPoint(x: crop.minX + down * crop.width, y: crop.minY + across * crop.height)
      case 180: return CGPoint(x: crop.maxX - across * crop.width, y: crop.minY + down * crop.height)
      case 270: return CGPoint(x: crop.maxX - down * crop.width, y: crop.maxY - across * crop.height)
      default: return CGPoint(x: crop.minX + across * crop.width, y: crop.maxY - down * crop.height)
      }
    }
    let corner = point(left, top)
    let opposite = point(right, bottom)
    return CGRect(
      x: min(corner.x, opposite.x), y: min(corner.y, opposite.y),
      width: abs(corner.x - opposite.x), height: abs(corner.y - opposite.y))
  }
}
package struct Mark: Codable, Equatable {
  package var file: String
  package var page: Int
  package var note, part, quote: String?
  package var textStart: Int?
  package var bounds: Bounds?
  package var deducted: Double?
  package init(file: String, page: Int) {
    self.file = file
    self.page = page
  }
}
package struct Grade: Codable {
  package let index: Int
  package let score: Double
  package let feedback: String
  package let annotations: [Mark]?
}
package struct Record: Decodable {
  package var adjustment: Double?
  package var adjustmentReason: String?
  package let complete: Bool
  package let grades: [Grade]
  package let feedback: String
  package let memberEvidence, groupFile: String?
}
package struct LogLine: Decodable {
  package let kind, text: String
  /// Tool lines only: running, succeeded, failed, or canceled.
  package var status: String?
  package var toolError: String?
}
package struct Job: Decodable {
  package var issue: String?
  package var questionId: UInt64?
  package var questionOptions: [String]?
  package var multiSelect: Bool?
  package let index: Int
  package let status: String
  package let error: String?
  package let grades: [Grade]?
  package let log: [LogLine]?
  package let drawings: [String: [Mark]]?
  package var reviewing: Bool?
  package var identifyOnly: Bool?
  package var question: Int?
  package var startedAt: Double?
  package var finishedAt: Double?
  package var active: Bool { ["grading", "canceling"].contains(status) }
}
package struct SubmissionAttempt: Decodable, Identifiable, Equatable {
  package let label: String?
  package let index, number: Int
  package let modifiedAt: Int64
  package let late: Bool
  package var id: Int { index }
  package func label(latest: Int) -> String {
    let name =
      label ?? (index == latest
        ? "Latest submission" : number > 0 ? "Attempt \(number)" : "Earlier submission")
    let date = Date(timeIntervalSince1970: Double(modifiedAt) / 1000)
    return name + (late ? " · Late" : "")
      + (modifiedAt > 0 ? " · " + date.formatted(date: .abbreviated, time: .shortened) : "")
  }
}
package struct Handin: Decodable {
  package let index: Int
  package let attempts: [SubmissionAttempt]?
  package let files: [String]?
  package let student: Student?

  package struct Student: Decodable {
    package let studentId: String
  }

  package func matches(_ other: Handin) -> Bool {
    guard let student, let files else { return false }
    return student.studentId == other.student?.studentId && files == other.files
  }
}
package struct SubmissionFile: Codable, Identifiable, Hashable {
  package let id, submission: Int
  package let key, name, kind: String
}
package struct Snapshot: Decodable {
  package let generation, queued, running: Int
  package let homework: Homework
  package let rows: [Row]
  package let records: [Record]
  package let files: [SubmissionFile]
  package let jobs: [Job]?
  package let source, reference, notice: String
  package let prepared: Bool
  package var gradingPaused: Bool?
  package var submissions: [Handin]?
  package var groups: [SubmissionGroup]?
  package var groupRoster: [RosterIdentity]?
}

package enum QueueFilter: String, CaseIterable {
  case all = "All"
  case todo = "To grade"
  case graded = "Graded"
  case issues = "Issues"
}
package struct EditKey: Hashable, Codable {
  package let book: String
  package let route: String
  package let row: String
  package let criterion: Int
  package init(book: String, route: String, row: String, criterion: Int) {
    self.book = book
    self.route = route
    self.row = row
    self.criterion = criterion
  }
}
package struct Draft {
  package let raw: String
  package var error: String?
  package let revision = UUID()
  package init(_ raw: String) { self.raw = raw }

  package func score(upTo maximum: Double) -> Double? {
    guard let score = try? Double(raw.trimmingCharacters(in: .whitespaces), format: .number, lenient: false),
      score.isFinite, score >= 0, score <= maximum
    else { return nil }
    return score
  }
}

package struct ReviewScores {
  package let byQuestion: [Int: Double]
  package let earned, possible, total: Double

  private let adjustment, maximum: Double

  package init(
    _ scores: [Int: Double], homework: Homework, displayTotal: Double?, adjustment: Double = 0
  ) {
    self.adjustment = adjustment
    maximum = homework.totalPoints
    byQuestion = scores
    earned = scores.sorted { $0.key < $1.key }.reduce(0) { $0 + $1.value }
    possible = homework.questions.reduce(0) { $0 + $1.totalPoints }
    total = displayTotal ?? homework.totalPoints
  }

  package var final: Double {
    guard possible > 0 else { return 0 }
    guard adjustment != 0, maximum > 0 else { return earned / possible * total }
    let base = (earned / possible * maximum * 100).rounded()
    let adjusted = max(0, base + (adjustment * 100).rounded())
    return (adjusted / maximum * total).rounded() / 100
  }
}

package struct Review {
  package private(set) var session: Snapshot?
  private(set) var groupQueue: GroupQueue?
  package var jobs: [Int: Job] = [:]
  package var selected: String?
  package var search = ""
  package var filter: QueueFilter = .all
  package init() {}
  package mutating func apply(_ next: Snapshot, reconnect: Bool = false) {
    if reconnect || session?.generation != next.generation || next.jobs != nil { jobs.removeAll() }
    if let groups = next.groups {
      let visible = Set(groups.map(\.queue))
      jobs = jobs.filter { visible.contains($0.key) }
    }
    for job in next.jobs ?? [] { jobs[job.index] = job }
    let previousGroup = group(containing: selected)?.id
    session = next
    groupQueue = next.groupQueue
    if current == nil {
      if let queue = visibleGroups {
        let successor = queue.groups.first { $0.id == previousGroup } ?? queue.groups.first
        selected = successor?.rows.first?.id
      } else {
        selected = visible.first?.id
      }
    }
  }
  package var current: Row? { session?.rows.first { $0.id == selected } }
  /// True while any submission in the open homework is queued or grading.
  package var gradingActive: Bool {
    (session?.running ?? 0) + (session?.queued ?? 0) > 0
      || jobs.values.contains { $0.active || $0.status == "queued" }
  }
  /// True when the row's submission is queued or grading and can be canceled.
  package func cancellable(_ row: Row) -> Bool {
    guard row.queue >= 0, let job = jobs[row.queue] else { return false }
    return job.active || job.status == "queued"
  }
  package func canEdit(_ row: Row) -> Bool {
    row.record >= 0 && !cancellable(row)
  }
  package func record(_ row: Row) -> Record? {
    guard let records = session?.records, records.indices.contains(row.record) else { return nil }
    return records[row.record]
  }
  package func gradesByIndex(_ row: Row) -> [Int: Grade] {
    var result: [Int: Grade] = [:]
    for grade in record(row)?.grades ?? [] { result[grade.index] = grade }
    if let job = jobs[row.queue], job.active, session?.homework.groupWork != true || row.kind == "group" {
      for grade in job.grades ?? [] { result[grade.index] = grade }
    }
    return result
  }
  package func grades(_ row: Row) -> [Grade] {
    gradesByIndex(row).values.sorted { $0.index < $1.index }
  }
  package func displayedScores(
    _ row: Row, grades: [Int: Grade], homework: Homework, book: String, drafts: [EditKey: Draft]
  ) -> [Int: Double] {
    var scores = grades.mapValues(\.score)
    guard canEdit(row) else { return scores }
    for (key, draft) in drafts where key.book == book && key.route == homework.route
      && key.row == row.id && draft.error == nil && homework.questions.indices.contains(key.criterion) {
      if let score = draft.score(upTo: homework.questions[key.criterion].totalPoints) {
        scores[key.criterion] = score
      }
    }
    return scores
  }
  package func matches(_ row: Row) -> Bool {
    switch filter {
    case .all: return true
    case .todo: return row.queue >= 0 && record(row)?.complete != true
    case .graded: return record(row)?.complete == true
    case .issues:
      return jobs[row.queue]?.status == "error"
        || (record(row)?.complete == false && !grades(row).isEmpty)
    }
  }
  package var visible: [Row] {
    if let visibleGroups { return visibleGroups.rows }
    return (session?.rows ?? []).filter { row in
      row.id == selected
        || (matches(row)
          && (search.isEmpty
            || (row.name + " " + row.displayId).localizedCaseInsensitiveContains(search)))
    }
  }
  package func neighbor(_ delta: Int) -> String? {
    let list = visible
    guard let position = list.firstIndex(where: { $0.id == selected }), list.indices.contains(position + delta)
    else { return nil }
    return list[position + delta].id
  }
}

extension Course {
  package static let unassigned = Course(id: 0, name: "Unassigned", label: "Unassigned")
}
