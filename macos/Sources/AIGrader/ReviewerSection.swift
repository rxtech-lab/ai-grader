import GraderKit
import SwiftUI

struct ReviewerSection: View {
  @ObservedObject var model: Workspace
  @Binding var panel: ReviewPanel
  var required = false
  var saved = false
  @State private var editing: GradingReviewer?

  var body: some View {
    Section {
      if !required { Toggle("Review before saving", isOn: $panel.enabled) }
      if panel.enabled {
        ForEach(Array(panel.members.enumerated()), id: \.element.id) { index, member in
          Button { editing = member } label: {
            HStack {
              Image(systemName: "person.crop.circle").foregroundStyle(.tint)
              VStack(alignment: .leading, spacing: 3) {
                Text("Reviewer \(index + 1)").fontWeight(.medium)
                if !member.instructions.isEmpty {
                  Text(member.instructions).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                }
              }
              Spacer()
              Text(summary(member)).foregroundStyle(.secondary).lineLimit(1)
              Image(systemName: "chevron.right").font(.caption).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
          }
          .buttonStyle(.plain)
          .accessibilityIdentifier("grading-reviewer-\(index)")
        }
        Button("Add Reviewer…", systemImage: "plus") { editing = GradingReviewer() }
          .accessibilityIdentifier("grading-add-reviewer")
      }
    } header: {
      Text("Reviewers")
    } footer: {
      if !panel.enabled {
        Text("Add a second opinion before saving grades.")
      } else if panel.members.count > 1 {
        Text(saved
          ? "Reviewers check the saved grades in order. The main grader resolves disagreements and saves final grades."
          : "Reviewers check the draft in order. The main grader resolves disagreements and saves final grades.")
      } else {
        Text(saved
          ? "The reviewer checks the saved grades against the submission and rubric, then saves corrections."
          : "The main grader drafts scores first. Only the reviewer’s final grades are saved.")
      }
    }
    .sheet(item: $editing) { member in
      ReviewerEditor(model: model, panel: $panel, draft: member)
    }
  }

  private func summary(_ member: GradingReviewer) -> String {
    let name = model.acpClients.first { $0.agentKey == member.agent }?.name
      ?? (member.agent == "codex" ? "Codex" : member.agent)
    let label = model.modelCatalog[member.agent]?.first { $0.id == member.model }?.label
    return name + " · " + (member.model.isEmpty ? "Default" : label ?? member.model)
  }
}

private struct ReviewerEditor: View {
  @ObservedObject var model: Workspace
  @Binding var panel: ReviewPanel
  @State var draft: GradingReviewer
  @Environment(\.dismiss) private var dismiss
  @State private var confirmRemoval = false
  @State private var error = ""
  @State private var loading = false
  private var index: Int? { panel.members.firstIndex { $0.id == draft.id } }

  var body: some View {
    NavigationStack {
      Form {
        Section {
          GradingRoleFields(model: model, agent: $draft.agent, selection: $draft.model, guidance: $draft.instructions)
          if !error.isEmpty {
            FormError(message: error)
            Button("Retry") { Task { await loadModels() } }
          }
        } footer: {
          Text("Give this reviewer a focus, such as checking partial credit or verifying individual contributions.")
        }
        if index != nil && panel.members.count > 1 {
          Section {
            Button("Remove Reviewer…", role: .destructive) { confirmRemoval = true }
          }
        }
      }
      .formStyle(.grouped)
      .navigationTitle(index.map { "Reviewer \($0 + 1)" } ?? "Add Reviewer")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
        ToolbarItem(placement: .confirmationAction) {
          Button(index == nil ? "Add" : "Save") {
            panel.save(draft)
            dismiss()
          }
        }
      }
    }
    .sheetFrame(width: 490, height: 360)
    .overlay { if loading { StatusOverlay(text: "Loading models…") } }
    .task(id: draft.agent) { await loadModels() }
    .confirmationDialog("Remove this reviewer?", isPresented: $confirmRemoval, titleVisibility: .visible) {
      Button("Remove Reviewer", role: .destructive) {
        panel.remove(draft)
        dismiss()
      }
    }
  }

  private func loadModels() async {
    let agent = draft.agent
    error = ""
    loading = true
    defer { if agent == draft.agent { loading = false } }
    do { try await model.loadModels(agent) } catch {
      if !Task.isCancelled && agent == draft.agent { self.error = error.localizedDescription }
    }
  }
}
