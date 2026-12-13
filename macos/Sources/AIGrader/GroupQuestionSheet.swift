import GraderKit
import SwiftUI

struct GroupQuestionSheet: View {
  @ObservedObject var model: Workspace
  @Environment(\.dismiss) private var dismiss
  @State private var selected: String

  init(model: Workspace, start: String? = nil) {
    self.model = model
    _selected = State(initialValue: start ?? "")
  }
  @State private var answers: [String: String] = [:]
  @State private var search = ""
  @State private var sending = false
  @State private var failure = ""

  private var pending: [GroupQuestion] { model.review.groupQuestions }
  private var current: GroupQuestion? { pending.first { $0.id == selected } ?? pending.first }

  var body: some View {
    NavigationStack {
      Form {
        if let question = current {
          Section {
            if pending.count > 1 {
              Picker("Submission", selection: Binding(get: { question.id }, set: { selected = $0 })) {
                ForEach(pending) { item in
                  Text(item.file.map { item.name + " · " + $0 } ?? item.name).tag(item.id)
                }
              }
            }
            LabeledContent(question.file == nil ? "Submission" : "Group", value: question.name)
            if let file = question.file { LabeledContent("Report", value: file).textSelection(.enabled) }
          }
          Section {
            Text(question.issue).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
          } header: {
            Label(question.identifying ? "Identify group members" : "Instructor clarification",
              systemImage: "questionmark.bubble.fill")
          }
          if let roster = model.review.session?.groupRoster, !roster.isEmpty {
            rosterSearch(roster, question: question)
          }
          Section {
            TextField("Answer",
              text: Binding(get: { answers[question.id] ?? "" }, set: { answers[question.id] = $0 }),
              axis: .vertical)
              .labelsHidden().lineLimit(4...9)
          } header: {
            Text("Your answer")
          } footer: {
            Text(question.liveID == nil
              ? "The answer will be used to review this submission again."
              : "Grading will continue with your answer.")
          }
          if !failure.isEmpty { Section { FormError(message: failure) } }
        }
      }
      .formStyle(.grouped)
      .navigationTitle("Grading Questions")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) { Button("Later") { dismiss() } }
        ToolbarItem(placement: .confirmationAction) {
          Button("Send Answer") { if let question = current { submit(question) } }
            .disabled((answers[current?.id ?? ""] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
      }
    }
    .sheetFrame(width: 560, height: 580)
    .disabled(sending)
    .interactiveDismissDisabled(sending)
    .overlay { if sending { StatusOverlay(text: "Sending answer…") } }
    .onChange(of: current?.id) { _, id in
      search = ""
      failure = ""
      if id == nil { dismiss() }
    }
  }

  private func rosterSearch(_ roster: [RosterIdentity], question: GroupQuestion) -> some View {
    Section("Class roster") {
      TextField("Student", text: $search, prompt: Text("Search by name or roster ID")).labelsHidden()
      if !search.isEmpty {
        let matches = roster.filter { $0.label.localizedCaseInsensitiveContains(search) }
        if matches.isEmpty { Text("No matching students").foregroundStyle(.secondary) }
        ForEach(matches.prefix(6).indices, id: \.self) { index in
          Button {
            var answer = answers[question.id, default: ""]
            if !answer.isEmpty { answer += "\n" }
            answers[question.id] = answer + matches[index].label
            search = ""
          } label: {
            Label(matches[index].label, systemImage: "plus.circle")
          }
        }
      }
    }
  }

  private func submit(_ question: GroupQuestion) {
    guard let snapshot = model.review.session, let answer = answers[question.id] else { return }
    sending = true
    let route = model.activeRoute
    Task {
      defer { sending = false }
      do {
        try await model.action(route + "/answer-group-question", values: [
          "homeworkGeneration": snapshot.generation, "index": question.queue,
          "issue": question.issue, "answer": answer, "questionId": question.liveID ?? 0
        ])
      } catch { failure = error.localizedDescription }
    }
  }
}
