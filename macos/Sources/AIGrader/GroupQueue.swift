import GraderKit
import SwiftUI

/// Keep the current student visible while scrolling through a shared report's rubric.
struct GroupStudentPicker: View {
  private let team: GroupRows
  private let index: Int
  private let select: (Row.ID) -> Void

  init?(review: Review, select: @escaping (Row.ID) -> Void) {
    guard let team = review.group(containing: review.selected), !team.unresolved, team.rows.count > 1,
      let index = team.rows.firstIndex(where: { $0.id == review.selected }) else { return nil }
    self.team = team
    self.index = index
    self.select = select
  }

  var body: some View {
    let rows = team.rows
    let current = rows[index]
    VStack(spacing: 6) {
      HStack {
        Label(team.group.name, systemImage: "person.2.fill")
          .lineLimit(1).truncationMode(.middle)
        Spacer(minLength: 4)
        Text("Student \(index + 1) of \(rows.count)").monospacedDigit().fixedSize()
      }
      .font(.caption.weight(.medium))
      .foregroundStyle(.secondary)
      HStack(spacing: 8) {
        Picker("Student", selection: Binding(get: { current.id }, set: select)) {
          ForEach(rows) { row in
            Text(label(row)).tag(row.id)
          }
        }
        .labelsHidden()
        .pickerStyle(.menu)
        .lineLimit(1)
        .accessibilityIdentifier("group-student-picker")
        .help(label(current))
        ControlGroup {
          Button("Previous student", systemImage: "chevron.left") { select(rows[index - 1].id) }
            .disabled(index == 0)
            .help("Previous student in this group")
          Button("Next student", systemImage: "chevron.right") { select(rows[index + 1].id) }
            .disabled(index == rows.count - 1)
            .help("Next student in this group")
        }
        .labelStyle(.iconOnly)
        .fixedSize()
      }
    }
    .padding(.horizontal, 16)
    .padding(.vertical, 10)
  }

  private func label(_ row: Row) -> String {
    row.displayId.isEmpty ? row.name : "\(row.name) · \(row.displayId)"
  }
}

/// The shared submission has one job. Only its members have scores.
struct GroupLabel: View {
  let team: GroupRows
  let review: Review

  private var group: SubmissionGroup { team.group }

  private var job: Job? { review.jobs[group.queue] }

  var body: some View {
    let graded = team.rows.filter { review.record($0)?.complete == true }.count
    HStack(spacing: 9) {
      Monogram(name: group.name, group: true)
      VStack(alignment: .leading, spacing: 2) {
        Text(group.name).fontWeight(.semibold).lineLimit(1)
        HStack(spacing: 5) {
          Text(subtitle(graded: graded))
            .truncationMode(team.unresolved && job?.identifyOnly != true ? .middle : .tail)
          if let job, job.identifyOnly == true, job.active, let start = job.startedAt, start > 0 {
            Text(Date(timeIntervalSince1970: start / 1000), style: .timer)
              .monospacedDigit().fixedSize()
          }
        }
        .font(.caption).foregroundStyle(.secondary).lineLimit(1)
      }
      Spacer(minLength: 2)
      if job?.active == true {
        ProgressView().controlSize(.mini)
      } else if job?.status == "queued" {
        Image(systemName: "clock").foregroundStyle(.secondary)
      } else if job?.status == "error" {
        Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
          .help(job?.error ?? "Check activity")
      } else if !team.unresolved && graded == team.rows.count {
        Image(systemName: "checkmark.circle.fill").foregroundStyle(.green).help("All members graded")
      }
    }
    .padding(.vertical, 4)
    .contentShape(Rectangle())
    .accessibilityElement(children: .combine)
    .accessibilityIdentifier("group-" + group.id)
    .help(group.file)
  }

  private func subtitle(graded: Int) -> String {
    if let status = job?.identificationStatus { return status }
    if job?.status == "queued" { return "Queued" }
    if job?.active == true { return job?.reviewing == true ? "Reviewing…" : "Grading…" }
    if team.unresolved { return group.file }
    let count = team.rows.count
    let label = count == 1 ? "1 member" : "\(count) members"
    if graded == 0 { return label + " · To grade" }
    return label + (graded == count ? " · Graded" : " · \(graded) graded")
  }
}

struct IdentificationOverlay: View {
  let progress: IdentificationProgress

  var body: some View {
    HStack(spacing: 10) {
      ProgressView().controlSize(.small)
      VStack(alignment: .leading, spacing: 3) {
        Text("Identifying group members").font(.callout.weight(.semibold))
        Text("\(progress.identified) identified · \(progress.active) active · \(progress.queued) queued")
          .foregroundStyle(.secondary)
        if progress.failed > 0 {
          Text("Needs attention · \(progress.failed)").foregroundStyle(.orange)
        }
      }
      .font(.caption.monospacedDigit())
    }
    .padding(.horizontal, 14).padding(.vertical, 10)
    .background(Color(nsColor: .windowBackgroundColor), in: RoundedRectangle(cornerRadius: 14))
    .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(.separator, lineWidth: 0.5))
    .padding(8)
    .accessibilityElement(children: .combine)
  }
}

extension MainView {
  @ViewBuilder func renameGroupButton(_ group: SubmissionGroup) -> some View {
    if let snapshot = model.review.session {
      Button("Rename Group…", systemImage: "pencil") {
        renamingGroup = GroupRename(group: group, route: snapshot.homework.route,
                                    generation: model.generation, homeworkGeneration: snapshot.generation)
      }
    }
  }

  // Give each member its own List row so selection and layout share the same bounds.
  @ViewBuilder func groupList(_ queue: GroupQueue) -> some View {
    ForEach(queue.groups) { team in
      if let first = team.rows.first {
        if team.unresolved {
          GroupLabel(team: team, review: model.review)
            .padding(.leading, 18)
            .tag(first.id)
        } else {
          memberList(id: team.id, name: team.group.name, rows: team.rows) {
            Button {
              let selected = team.rows.first { $0.id == model.review.selected } ?? first
              if model.selectRow(selected.id) { expandedGroups.insert(team.id) }
            } label: {
              GroupLabel(team: team, review: model.review)
            }
            .contextMenu {
              gradingMenu(first, shared: true)
              renameGroupButton(team.group)
            }
          }
        }
      }
    }
    if !queue.unassigned.isEmpty {
      memberList(id: "unassigned", name: "Unassigned", rows: queue.unassigned) {
        Button {
          toggleMembers("unassigned")
        } label: {
          Label("Unassigned (\(queue.unassigned.count))", systemImage: "person.crop.circle.badge.questionmark")
            .foregroundStyle(.secondary).padding(.vertical, 6)
            .frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
        }
        .disabled(!model.review.search.isEmpty)
      }
    }
  }

  @ViewBuilder private func memberList<Header: View>(
    id: String, name: String, rows: [Row], @ViewBuilder header: () -> Header
  ) -> some View {
    let searching = !model.review.search.isEmpty
    let expanded = searching || expandedGroups.contains(id)
    HStack(spacing: 0) {
      Button {
        toggleMembers(id)
      } label: {
        Image(systemName: expanded ? "chevron.down" : "chevron.forward")
          .font(.caption.weight(.bold)).foregroundStyle(.secondary)
          .frame(width: 18, height: 36).contentShape(Rectangle())
      }
      .accessibilityLabel(expanded ? "Collapse \(name)" : "Expand \(name)")
      .disabled(searching)
      header()
    }
    .buttonStyle(.plain)
    .selectionDisabled()
    if expanded {
      ForEach(rows) { row in
        studentRow(row).padding(.leading, 32)
      }
    }
  }

  private func toggleMembers(_ id: String) {
    if expandedGroups.contains(id) { expandedGroups.remove(id) } else { expandedGroups.insert(id) }
  }

  func revealMember() {
    guard let selected = model.review.selected, model.review.session?.groups != nil else { return }
    expandedGroups = [model.review.group(containing: selected)?.id ?? "unassigned"]
  }
}
