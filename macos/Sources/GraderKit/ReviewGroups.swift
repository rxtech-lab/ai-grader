import Foundation

/// One shared submission. Scores and feedback remain on the referenced student rows.
package struct SubmissionGroup: Decodable, Identifiable {
  package let id, name, file: String
  package let queue: Int
  package let rowIds: [String]
}

package struct GroupRows: Identifiable {
  package let group: SubmissionGroup
  package let rows: [Row]
  package var id: String { group.id }
  package var unresolved: Bool { rows.first?.kind == "group" }
}

package struct GroupQueue {
  package var groups: [GroupRows] = []
  package var unassigned: [Row] = []
  package var rows: [Row] { groups.flatMap(\.rows) + unassigned }
}

extension Job {
  package var lastInstructorPrompt: String? {
    let prefix = "Waiting for instructor: "
    guard let last = log?.last, last.kind == "status",
      last.text.hasPrefix(prefix) else { return nil }
    return String(last.text.dropFirst(prefix.count))
  }

  package var identificationStatus: String? {
    guard identifyOnly == true else { return nil }
    if issue != nil { return "Needs clarification" }
    switch status {
    case "queued": return "Identification queued"
    case "canceling": return "Canceling identification…"
    case "grading":
      return log?.last { $0.kind == "status" && !$0.text.isEmpty }?.text ?? "Identifying members…"
    case "error": return "Identification failed"
    case "canceled": return "Identification canceled"
    default: return nil
    }
  }
}

package struct IdentificationProgress {
  package var identified = 0
  package var active = 0
  package var queued = 0
  package var failed = 0
}

extension Snapshot {
  var groupQueue: GroupQueue? {
    guard homework.groupWork == true, let groups else { return nil }
    var pending = Dictionary(rows.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
    var result = GroupQueue()
    for group in groups {
      let members = group.rowIds.compactMap { pending.removeValue(forKey: $0) }
      if !members.isEmpty {
        result.groups.append(GroupRows(group: group, rows: members))
      }
    }
    result.unassigned = rows.filter { pending[$0.id] != nil }
    return result
  }
}

extension Review {
  /// Count reports across the homework, even when search hides some of them.
  package var identificationProgress: IdentificationProgress? {
    guard let groupQueue else { return nil }
    var progress = IdentificationProgress()
    for team in groupQueue.groups where team.group.queue >= 0 {
      guard let job = jobs[team.group.queue], job.identifyOnly == true else {
        if !team.unresolved { progress.identified += 1 }
        continue
      }
      switch job.status {
      case "done": progress.identified += 1
      case "grading", "canceling": progress.active += 1
      case "queued": progress.queued += 1
      case "error": progress.failed += 1
      default: break
      }
    }
    return progress.active + progress.queued > 0 ? progress : nil
  }

  package var unidentifiedReports: [Row] {
    guard let session, session.homework.groupWork == true else { return [] }
    return session.rows.filter { $0.kind == "group" && $0.queue >= 0 && !cancellable($0) }
  }

  package func group(containing id: Row.ID?) -> GroupRows? {
    guard let id else { return nil }
    return groupQueue?.groups.first { $0.group.rowIds.contains(id) }
  }

  /// A shared run replaces marks for everyone, including a previously scored teammate.
  package func hasSavedGrades(_ row: Row) -> Bool {
    guard let team = group(containing: row.id) else { return record(row)?.complete == true }
    return !team.rows.isEmpty && team.rows.allSatisfy { record($0)?.complete == true }
  }

  package func isRegrade(_ row: Row) -> Bool {
    guard let team = group(containing: row.id) else { return record(row)?.complete == true }
    return team.rows.contains { record($0)?.grades.isEmpty == false }
  }

  /// Search the report and all members together. Matching teams stay intact.
  package var visibleGroups: GroupQueue? {
    guard var queue = groupQueue else { return nil }
    let query = search.trimmingCharacters(in: .whitespacesAndNewlines)
    if query.isEmpty && filter == .all { return queue }

    func found(_ row: Row) -> Bool {
      query.isEmpty || (row.name + " " + row.displayId).localizedCaseInsensitiveContains(query)
    }
    queue.groups = queue.groups.filter { team in
      let group = team.group
      guard query.isEmpty || (group.name + " " + group.file).localizedCaseInsensitiveContains(query)
        || team.rows.contains(where: found)
      else { return false }
      return filter == .graded ? team.rows.allSatisfy(matches) : team.rows.contains(where: matches)
    }
    queue.unassigned = queue.unassigned.filter { matches($0) && found($0) }
    return queue
  }
}

package struct RosterIdentity: Decodable {
  package let name, studentId: String
  package var label: String { studentId.isEmpty ? name : "\(name) · \(studentId)" }
}

package struct GroupQuestion: Identifiable {
  package let queue: Int
  package let name: String
  package let file: String?
  package let liveID: UInt64?
  package let options: [String]
  package let multiSelect: Bool
  package let issue: String
  package let identifying: Bool
  package let id: String
}

extension Review {
  package var groupQuestions: [GroupQuestion] {
    jobs.keys.sorted().compactMap { groupQuestion(for: $0) }
  }

  package func groupQuestion(for queue: Int) -> GroupQuestion? {
    guard let session, let job = jobs[queue], let issue = job.issue, !issue.isEmpty,
      (job.status == "grading" && job.questionId != nil) || job.status == "error"
    else { return nil }
    let group = session.groups?.first { $0.queue == queue }
    guard let name = group?.name ?? session.rows.first(where: { $0.queue == queue })?.name else { return nil }
    let identity = job.questionId.map(String.init) ?? String(job.finishedAt ?? 0)
    return GroupQuestion(queue: queue, name: name, file: group?.file, liveID: job.questionId,
      options: job.questionOptions ?? [], multiSelect: job.multiSelect == true,
      issue: issue, identifying: job.identifyOnly == true,
      id: "\(session.homework.route)/\(session.generation)/\(queue)/\(identity)")
  }
}
