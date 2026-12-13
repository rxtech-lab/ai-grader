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
  private struct Draft {
    var choices: Set<String> = []
    var custom = false
    var text = ""

    func answer(for question: GroupQuestion) -> String {
      var parts = question.options.filter(choices.contains)
      if question.options.isEmpty || custom {
        let value = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return "" }
        parts.append(value)
      }
      return parts.joined(separator: "\n")
    }
  }

  @State private var answers: [String: Draft] = [:]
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
          Section {
            answerFields(question, draft: Binding(
              get: { answers[question.id] ?? Draft() },
              set: { answers[question.id] = $0 }))
          } header: {
            Text(question.options.isEmpty ? "Your answer"
              : question.multiSelect ? "Select all that apply" : "Select one")
          } footer: {
            Text(question.liveID == nil
              ? "The answer will be used to review this submission again."
              : "Grading will continue with your answer.")
          }
          if let roster = model.review.session?.groupRoster, !roster.isEmpty {
            rosterSearch(roster, question: question)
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
            .disabled(current.map { answer(for: $0).isEmpty } ?? true)
        }
      }
    }
    .sheetFrame(width: 620, height: 640)
    .disabled(sending)
    .interactiveDismissDisabled(sending)
    .overlay { if sending { StatusOverlay(text: "Sending answer…") } }
    .onChange(of: current?.id) { _, id in
      search = ""
      failure = ""
      if id == nil { dismiss() }
    }
  }

  private func answer(for question: GroupQuestion) -> String {
    answers[question.id]?.answer(for: question) ?? ""
  }

  @ViewBuilder
  private func answerFields(_ question: GroupQuestion, draft: Binding<Draft>) -> some View {
    if !question.options.isEmpty {
      if question.multiSelect {
        ForEach(question.options, id: \.self) { option in
          Toggle(option, isOn: Binding(
            get: { draft.wrappedValue.choices.contains(option) },
            set: { checked in
              if checked {
                draft.wrappedValue.choices.insert(option)
              } else {
                draft.wrappedValue.choices.remove(option)
              }
            }))
            .toggleStyle(.checkbox)
            .fixedSize(horizontal: false, vertical: true)
        }
        Toggle("Other", isOn: draft.custom).toggleStyle(.checkbox)
      } else {
        ForEach(question.options, id: \.self) { option in
          choice(option, selected: draft.wrappedValue.choices.contains(option)) {
            draft.wrappedValue = Draft(choices: [option], text: draft.wrappedValue.text)
          }
        }
        choice("Other", selected: draft.wrappedValue.custom) {
          draft.wrappedValue = Draft(custom: true, text: draft.wrappedValue.text)
        }
      }
    }
    if question.options.isEmpty || draft.wrappedValue.custom {
      TextField(question.options.isEmpty ? "Answer" : "Custom answer", text: draft.text,
        prompt: Text("Type your answer"), axis: .vertical)
        .labelsHidden().lineLimit(3...9)
    }
  }

  private func choice(_ label: String, selected: Bool, action: @escaping () -> Void) -> some View {
    Button(action: action) {
      HStack(alignment: .firstTextBaseline, spacing: 9) {
        Image(systemName: selected ? "largecircle.fill.circle" : "circle")
          .foregroundStyle(selected ? Color.accentColor : Color.secondary)
          .accessibilityHidden(true)
        Text(label).fixedSize(horizontal: false, vertical: true)
      }
      .frame(maxWidth: .infinity, alignment: .leading)
      .contentShape(Rectangle())
    }
    .buttonStyle(.plain)
    .accessibilityAddTraits(selected ? .isSelected : [])
  }

  private func rosterSearch(_ roster: [RosterIdentity], question: GroupQuestion) -> some View {
    Section("Class roster") {
      TextField("Student", text: $search, prompt: Text("Search by name or roster ID")).labelsHidden()
      if !search.isEmpty {
        let matches = roster.filter { $0.label.localizedCaseInsensitiveContains(search) }
        if matches.isEmpty { Text("No matching students").foregroundStyle(.secondary) }
        ForEach(matches.prefix(6).indices, id: \.self) { index in
          Button {
            var draft = answers[question.id] ?? Draft()
            if !question.multiSelect { draft.choices.removeAll() }
            draft.custom = true
            if !draft.text.isEmpty { draft.text += "\n" }
            draft.text += matches[index].label
            answers[question.id] = draft
            search = ""
          } label: {
            Label(matches[index].label, systemImage: "plus.circle")
          }
        }
      }
    }
  }

  private func submit(_ question: GroupQuestion) {
    let answer = answer(for: question)
    guard let snapshot = model.review.session, !answer.isEmpty else { return }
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
