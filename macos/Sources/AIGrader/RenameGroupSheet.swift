import GraderKit
import SwiftUI

struct GroupRename: Identifiable {
  let group: SubmissionGroup
  let route, generation: String
  let homeworkGeneration: Int
  var id: String { group.id }
}

struct RenameGroupSheet: View {
  @ObservedObject var model: Workspace
  let target: GroupRename
  @Environment(\.dismiss) private var dismiss
  @State private var name = ""
  @State private var busy = false
  @State private var error = ""
  @FocusState private var focused: Bool

  private var trimmed: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

  var body: some View {
    NavigationStack {
      Form {
        Section {
          TextField("Group name", text: $name).focused($focused)
        } footer: {
          Text(target.group.file).lineLimit(2)
        }
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .navigationTitle("Rename Group")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Save") { save() }
            .disabled(trimmed.isEmpty || trimmed == target.group.name)
            .keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 440, height: 240)
    .onAppear { name = target.group.name; focused = true }
    .disabled(busy)
    .interactiveDismissDisabled(busy)
    .overlay { if busy { StatusOverlay(text: "Renaming group…") } }
  }

  private func save() {
    guard model.generation == target.generation, model.activeRoute == target.route else {
      error = "The homework changed. Reopen the group menu."
      return
    }
    busy = true
    Task {
      defer { busy = false }
      do {
        try await model.action(
          target.route + "/group-name",
          values: [
            "groupId": target.id, "original": target.group.name, "name": trimmed,
            "homeworkGeneration": target.homeworkGeneration
          ], method: "PUT")
        dismiss()
      } catch { self.error = error.localizedDescription }
    }
  }
}
