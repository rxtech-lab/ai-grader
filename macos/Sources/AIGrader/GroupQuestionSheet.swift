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
                  Text(item.group.name + " · " + item.group.file).tag(item.id)
                }
              }
            }
            LabeledContent("Group", value: question.group.name)
            LabeledContent("Report", value: question.group.file).textSelection(.enabled)
          }
          Section {
            Text(question.issue).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
          } header: {
            Label(question.identifying ? "Identify group members" : "Review group grading",
              systemImage: "questionmark.bubble.fill")
          }
          if let roster = model.review.session?.groupRoster, !roster.isEmpty {
            rosterSearch(roster, question: question)
          }
          Section {
            TextField("Answer",
              text: Binding(get: { answers[question.id] ?? "" }, set: { answers[question.id] = $0 }),
              prompt: Text("Confirm members or explain their contributions"), axis: .vertical)
              .labelsHidden().lineLimit(4...9)
          } header: {
            Text("Your answer")
          } footer: {
            Text("The agent will retry this submission with your answer.")
          }
          if !failure.isEmpty { Section { FormError(message: failure) } }
        }
      }
      .formStyle(.grouped)
      .navigationTitle("Grading Questions")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) { Button("Later") { dismiss() } }
        ToolbarItem(placement: .confirmationAction) {
          Button("Send and Retry") { if let question = current { submit(question) } }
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
          "homeworkGeneration": snapshot.generation, "index": question.group.queue,
          "issue": question.issue, "answer": answer
        ])
      } catch { failure = error.localizedDescription }
    }
  }
}
