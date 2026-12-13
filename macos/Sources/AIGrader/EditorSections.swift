import AppKit
import GraderKit
import SwiftUI

extension EditorView {
  @ViewBuilder var databaseFields: some View {
    if model.waiting {
      Section {
        HStack(spacing: 12) {
          ProgressView().controlSize(.small)
          Text("Verify your passkey in the browser")
          Spacer()
          Button("Cancel Unlock") { model.cancelUnlock() }
        }
      }
    } else if model.state?.unlocked != true {
      Section {
        LabeledContent {
          Button("Continue with Passkey") { model.unlock() }
        } label: {
          Text("Connection vault")
          Text("Unlock with your passkey to use saved databases.")
        }
      }
    }
    if let profiles = model.state?.profiles, !profiles.isEmpty {
      Section("Saved Connections") {
        ForEach(profiles, id: \.self) { key in
          HStack {
            Label(key, systemImage: key == model.state?.active ? "checkmark.circle.fill" : "cylinder")
            Spacer()
            Button("Edit") {
              work {
                let stored = try await json("/api/database/edit", ["key": key])
                applyProfile(stored)
              }
            }
            .buttonStyle(.borderless)
            Button("Use") {
              work {
                try await model.activate(["key": key])
                dismiss()
              }
            }
          }
        }
      }
    }
    Section("Connection") {
      Picker("Database type", selection: $driver) {
        Text("Local SQLite").tag("sqlite")
        Text("Turso").tag("turso")
        Text("PostgreSQL").tag("postgres")
      }
      if driver == "postgres" {
        SecureField("Connection string", text: $path, prompt: Text("postgres://…"))
      } else {
        TextField(
          driver == "sqlite" ? "SQLite file" : "Turso URL", text: $path,
          prompt: Text(driver == "sqlite" ? "/path/to/grader.db" : "libsql://…"))
      }
      if driver == "turso" { SecureField("Database token", text: $token) }
      if driver == "sqlite" {
        HStack {
          Spacer()
          Button("Open Database…") { Task { if let url = await choosePath() { path = url.path } } }
          Button("New Database…") {
            Task {
              if let url = await choosePath(save: true, name: "grader.db") {
                path = url.path
                create = true
              }
            }
          }
        }
      }
      Toggle("Create a gradebook at an empty destination", isOn: $create)
    }
    Section {
      LabeledContent {
        HStack(spacing: 10) {
          if !tested.isEmpty {
            Label(
              tested.capitalized,
              systemImage: tested == "recognized" ? "checkmark.circle.fill" : "info.circle.fill"
            )
            .foregroundStyle(tested == "recognized" ? .green : .secondary)
          }
          Button("Test Connection") {
            work {
              let probe = try await json("/api/database/probe", ["profile": profile])
              tested = probe["kind"] as? String ?? ""
            }
          }
        }
      } label: {
        Text("Connection test")
        Text("Checks whether the destination holds a gradebook.")
      }
    }
    Section("Maintenance") {
      LabeledContent {
        Button("Import Legacy Connection") {
          work { applyProfile(try await json("/api/database/import", [:])) }
        }
      } label: {
        Text("Legacy connection")
        Text("Bring over a connection from an earlier version.")
      }
      LabeledContent {
        Button("Reset Saved Connections…", role: .destructive) { reset = true }
      } label: {
        Text("Saved connections")
        Text("Remove the encrypted vault. Database files stay on disk.")
      }
    }
  }

  var filteredPeople: [[String: Any]] {
    guard !filter.isEmpty else { return people }
    return people.filter {
      "\($0["name"] as? String ?? "") \($0["displayId"] as? String ?? "")"
        .localizedCaseInsensitiveContains(filter)
    }
  }
  @ViewBuilder var peopleFields: some View {
    if editor == .roster {
      Section {
        LabeledContent {
          Button("Import Roster CSV…") {
            work {
              if let url = await choosePath() {
                try await model.action(classPath + "/roster", values: ["path": url.path])
                try await load()
              }
            }
          }
        } label: {
          Text("Roster file")
          Text("Adds new students and updates existing ones.")
        }
      }
    }
    Section {
      if people.count > 8 {
        TextField("Search", text: $filter, prompt: Text("Search students"))
      }
      if filteredPeople.isEmpty {
        Text(people.isEmpty ? "No students yet" : "No matching students")
          .foregroundStyle(.secondary)
      }
      ForEach(filteredPeople.indices, id: \.self) { index in
        let person = filteredPeople[index]
        let display = person["name"] as? String ?? ""
        Button {
          editingStudent = StudentEdit(values: person, classID: editor == .roster ? currentCourse : nil)
        } label: {
          HStack(spacing: 10) {
            Monogram(name: display, size: 28)
            VStack(alignment: .leading, spacing: 1) {
              Text(display).foregroundStyle(.primary)
              Text(person["displayId"] as? String ?? "").font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            Image(systemName: "pencil").foregroundStyle(.secondary)
              .help("Edit Student")
          }
          .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled((person["displayId"] as? String ?? "").isEmpty)
        .contextMenu {
          Button("Edit Student…", systemImage: "pencil") {
            editingStudent = StudentEdit(values: person, classID: editor == .roster ? currentCourse : nil)
          }
          if editor == .roster, let classID = currentCourse, let id = person["studentId"] as? String, !id.isEmpty {
            Button("Remove Student from Class…", systemImage: "person.badge.minus", role: .destructive) {
              enrollmentRemoval = EnrollmentRemoval(
                classID: classID, studentID: id, name: display, generation: model.generation)
            }
          }
        }
        .accessibilityHint("Edit Student")
        .accessibilityLabel("\(display) · \(person["displayId"] as? String ?? "")")
      }
    } header: {
      Text("Students · \(people.count)")
    }
  }

  @ViewBuilder var rubricFields: some View {
    Section("Details") {
      if editor == .newHomework {
        TextField("Homework ID", text: $homeworkID, prompt: Text("hw1"))
      }
      TextField("Title", text: $name)
      TextField("Description", text: $description, axis: .vertical).lineLimit(2...6)
      TextField("Final points", text: $maximum)
      Toggle(isOn: $group) {
        Text("Group work")
        Text("Review shared submissions by group and score each member individually.")
      }
    }
    Section {
      CriterionList(items: $columns, edit: { editingCriterion = $0 })
    } header: {
      Text("Criteria")
    } footer: {
      let sum = columns.compactMap { Double($0.points) }.reduce(0, +)
      Text("Criteria total \(sum.formatted()) points.")
    }
    if editor == .rubric {
      Section {
        Picker("Save mode", selection: $mode) {
          Text("Update").tag("update")
          Text("Replace").tag("replace")
          Text("Copy").tag("copy")
        }
        .pickerStyle(.segmented)
        if mode == "copy" { TextField("New ID", text: $copyID) }
      } header: {
        Text("Saving")
      } footer: {
        Text(
          mode == "update"
            ? "Keeps existing grades where criteria still match."
            : mode == "replace"
              ? "Replaces the rubric and clears grades for changed criteria."
              : "Saves the rubric as a new homework.")
      }
    }
  }

  @ViewBuilder var binFields: some View {
    Section {
      if entries.isEmpty {
        ContentUnavailableView("Recycle Bin Is Empty", systemImage: "trash")
      }
      ForEach(entries.indices, id: \.self) { index in
        HStack {
          Label {
            VStack(alignment: .leading, spacing: 1) {
              Text(entries[index]["name"] as? String ?? "")
              Text((entries[index]["kind"] as? String ?? "").capitalized)
                .font(.caption).foregroundStyle(.secondary)
              if ["enrollment", "submission"].contains(entries[index]["kind"] as? String ?? ""),
                let parent = entries[index]["parent"] as? String {
                Text(parent).font(.caption).foregroundStyle(.secondary)
              }
            }
          } icon: {
            Image(systemName: entries[index]["kind"] as? String == "class" ? "folder" : "doc.text")
          }
          Spacer()
          Button("Restore") {
            work {
              try await model.action(
                "/api/recycle-bin/restore",
                values: ["id": entries[index]["id"]!, "kind": entries[index]["kind"]!])
              try await load()
              try await model.refreshDatabase()
            }
          }
        }
      }
    }
  }

  @ViewBuilder var containerFields: some View {
    Section("Status") {
      LabeledContent {
        Button("Retry Recovery") {
          work("Recovering containers…") {
            if group {
              progress = "Preparing grading image…"
              _ = try await pullImage()
            }
            progress = "Recovering containers…"
            _ = try await json("/api/containers/retry", [:], timeout: 260)
            try await load()
          }
        }
      } label: {
        Text("Container runtime")
        Text(message.isEmpty ? "No status reported" : message).textSelection(.enabled)
      }
    }
    Section("Attempts") {
      if entries.isEmpty { Text("No container attempts").foregroundStyle(.secondary) }
      ForEach(entries.indices, id: \.self) { index in
        Button {
          work {
            let logs = try await json(
              "/api/containers/attempts/" + segment(entries[index]["id"] as? String ?? "") + "/logs")
            draft = (logs["entries"] as? [[String: Any]] ?? []).compactMap { $0["text"] as? String }
              .joined(separator: "\n")
          }
        } label: {
          LabeledContent(entries[index]["student"] as? String ?? "") {
            Text(entries[index]["status"] as? String ?? "")
          }
          .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
      }
    }
    if !draft.isEmpty {
      Section("Logs") {
        Text(draft).font(.caption.monospaced()).textSelection(.enabled)
      }
    }
  }

  func pathPicker(_ label: String, folder: Bool = false) -> some View {
    LabeledContent(label) {
      HStack {
        TextField(label, text: $path, prompt: Text(folder ? "Choose a folder" : "Choose a file"))
          .labelsHidden()
          .truncationMode(.middle)
        Button("Choose…") {
          Task { if let url = await choosePath(directory: folder) { path = url.path } }
        }
      }
    }
  }

  var groupReferenceFields: some View {
    Section {
      HStack {
        TextField("Group roster", text: $reference, prompt: Text("Optional file or HTTPS link"))
          .truncationMode(.middle)
        Button("Choose…") {
          Task { if let url = await choosePath() { reference = url.path } }
        }
        .accessibilityLabel("Choose group roster")
      }
      Toggle("Identify groups with agent", isOn: $identifyGroups)
    } header: {
      Text("Group membership")
    } footer: {
      Text("""
        The agent finds members in each report and can use a roster to match students. \
        Turn on identification to find groups before scoring. Graded submissions are skipped.
        """)
        .fixedSize(horizontal: false, vertical: true)
    }
  }

  @ViewBuilder var batchFields: some View {
    Section {
      ForEach(gradableRows) { row in
        Toggle(
          isOn: Binding(
            get: { batchSelection.contains(row.queue) },
            set: { isOn in
              if isOn { batchSelection.insert(row.queue) } else { batchSelection.remove(row.queue) }
            })
        ) {
          if let team = model.review.group(containing: row.id) {
            GroupLabel(team: team, review: model.review)
          } else {
            HStack(spacing: 10) {
              Monogram(name: row.name, group: row.kind == "group", size: 24)
              Text(row.name)
              Spacer()
              StatusBadge(status: RowStatus(review: model.review, row: row, displayTotal: model.displayTotal))
            }
          }
        }
        .accessibilityLabel(model.review.group(containing: row.id)?.group.name ?? row.name)
      }
    } header: {
      HStack {
        Text("Submissions · \(batchSelection.count) selected")
        Spacer()
        Button(batchSelection.count == gradableRows.count ? "Select None" : "Select All") {
          batchSelection =
            batchSelection.count == gradableRows.count ? [] : Set(gradableRows.map(\.queue))
        }
        .buttonStyle(.link).font(.caption)
      }
    }
    instructions
  }

  @ViewBuilder var instructions: some View {
    if !reviewSaved {
      Section("Main Grader") {
        TextField("Grading instructions", text: $draft,
          prompt: Text("Optional guidance for this run"), axis: .vertical)
          .lineLimit(2...8)
      }
    }
    if reviewerLoaded {
      ReviewerSection(model: model, panel: $reviewers, required: editor == .reviewGrading, saved: reviewSaved)
    } else {
      Section("Reviewers") {
        if error.isEmpty {
          ProgressView().controlSize(.small)
        } else {
          Button("Reload Reviewer Settings") { work { try await loadReviewer() } }
        }
      }
    }
  }
}
