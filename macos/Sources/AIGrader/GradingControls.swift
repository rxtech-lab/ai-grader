import GraderKit
import SwiftUI

struct GradingControlTarget {
  let route, gradebookGeneration: String
  let homeworkGeneration: Int
}

extension MainView {
  func gradingControls(_ snapshot: Snapshot) -> some View {
    let target = GradingControlTarget(
      route: model.activeRoute, gradebookGeneration: model.generation,
      homeworkGeneration: snapshot.generation)
    let active = model.review.gradingActive
    let paused = snapshot.gradingPaused == true
    return Menu {
      if active || paused {
        Section("\(snapshot.running) active · \(snapshot.queued) queued") {
          if paused {
            Button("Resume Grading", systemImage: "play") { changeGrading(target, paused: false) }
          } else {
            Button("Pause Grading", systemImage: "pause") { changeGrading(target, paused: true) }
          }
          Button("Stop Grading…", systemImage: "stop.circle", role: .destructive) {
            stopGradingTarget = target
          }
          if let row = model.review.current, model.review.cancellable(row) {
            Button("Cancel Selected Submission", systemImage: "xmark.circle") {
              cancelGrading(row)
            }
            .disabled(model.review.jobs[row.queue]?.status == "canceling")
          }
        }
      }
      Section { gradingActions(snapshot, route: target.route) }
      Button("Grading Team…", systemImage: "person.2.gearshape") { showGradingTeam = true }
    } label: {
      Label("Grading", systemImage: active ? "stop.circle" : "play.circle")
    }
    .disabled(model.offline != nil || !model.status.isEmpty)
    .accessibilityLabel("Grading")
    .accessibilityValue(paused ? (snapshot.running > 0 ? "Pausing" : "Paused") : (active ? "In progress" : "Idle"))
    .help(paused ? "Grading paused" : (active ? "Grading in progress" : "Grading actions"))
  }

  @ViewBuilder private func gradingActions(_ snapshot: Snapshot, route: String) -> some View {
    let group = snapshot.homework.groupWork == true
    let regrade = model.review.current.map { model.review.isRegrade($0) } == true
    Button(
      group ? (regrade ? "Regrade Group…" : "Grade Group…")
        : (regrade ? "Regrade Selected Student…" : "Grade Selected Student…"),
      systemImage: regrade ? "arrow.clockwise" : "checkmark.seal"
    ) {
      model.grade()
    }
    .disabled((model.review.current?.queue ?? -1) < 0)
    let count = model.review.groupQuestions.count
    if count > 0 {
      Button("Grading Questions (\(count))", systemImage: "questionmark.bubble") {
        groupQuestionStart = nil
        showGroupQuestions = true
      }
    }
    if group {
      let reports = model.review.unidentifiedReports
      Button("Identify Group Members (\(reports.count))", systemImage: "person.2") {
        model.identifyGroupMembers(reports)
      }
      .disabled(reports.isEmpty)
    }
    Button("Grade Selected Submissions…", systemImage: "checklist") {
      model.sheet = snapshot.prepared ? .batchGrade : .source
    }
    Button("Grade All Pending", systemImage: "bolt") {
      guard snapshot.prepared else {
        model.sheet = .source
        return
      }
      model.perform("Queuing submissions…") {
        try await model.action(route + "/grade", values: ["skipCompleted": true])
      }
    }
  }

  func cancelGrading(_ row: Row) {
    let route = model.activeRoute + "/cancel"
    model.perform("Canceling submission…") {
      try await model.action(route, values: ["indices": [row.queue]])
    }
  }

  func changeGrading(_ target: GradingControlTarget, paused: Bool?) {
    let message = paused.map { $0 ? "Pausing grading…" : "Resuming grading…" } ?? "Stopping grading…"
    model.perform(message) {
      guard target.route == model.activeRoute, target.gradebookGeneration == model.generation,
        target.homeworkGeneration == model.review.session?.generation
      else { throw GraderError("The submissions changed. Reopen the grading controls.") }
      var values: [String: Any] = ["homeworkGeneration": target.homeworkGeneration]
      if let paused {
        values["paused"] = paused
        try await model.action(target.route + "/grading-pause", values: values, method: "PUT")
      } else {
        try await model.action(target.route + "/cancel", values: values)
      }
    }
  }
}
