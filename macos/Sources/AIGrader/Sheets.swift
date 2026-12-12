import AppKit
import GraderKit
import SwiftUI

struct MarkEditor: View {
  @ObservedObject var model: Workspace
  let selection: MarkSelection
  @Environment(\.dismiss) var dismiss
  @State private var note: String
  @State private var points: String
  @State private var adjust = false
  @State private var criterion: Int
  @State private var deleting = false
  @State private var pending: PendingMark?
  @State private var busy = false
  @State private var error = ""
  init(model: Workspace, selection: MarkSelection) {
    self.model = model
    self.selection = selection
    _note = State(initialValue: selection.mark.note ?? "")
    _points = State(initialValue: selection.mark.deducted.map { String($0) } ?? "")
    _criterion = State(initialValue: selection.key.criterion)
  }
  var body: some View {
    NavigationStack {
      Form {
        Section {
          if let quote = selection.mark.quote {
            Text("“\(quote)”").italic().foregroundStyle(.secondary).lineLimit(6)
              .textSelection(.enabled)
          } else {
            Label("Page \(selection.mark.page)", systemImage: "doc.richtext")
              .foregroundStyle(.secondary)
          }
        } header: {
          Text("Selection")
        }
        Section {
          Picker("Criterion", selection: $criterion) {
            ForEach(
              Array((model.review.session?.homework.questions ?? []).enumerated()), id: \.offset
            ) { index, question in Text(question.title).tag(index) }
          }
          .disabled(selection.position >= 0)
          TextField("Comment", text: $note, prompt: Text("Explain the issue"), axis: .vertical)
            .lineLimit(3...8)
            .accessibilityIdentifier("annotation-comment")
          TextField("Deduction", text: $points, prompt: Text("0"))
            .accessibilityIdentifier("annotation-deduction")
        } header: {
          Text("Annotation")
        }
        Section {
          Toggle("Adjust the saved score", isOn: $adjust).accessibilityIdentifier("adjust-score")
        } footer: {
          Text("Subtracts the deduction from this criterion’s saved score.")
        }
        if selection.position >= 0 && pending == nil {
          Section {
            Button("Delete Annotation…", systemImage: "trash", role: .destructive) {
              deleting = true
            }
            .foregroundStyle(.red)
          }
        }
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .disabled(pending != nil)
      .navigationTitle(selection.position < 0 ? "Add Annotation" : "Edit Annotation")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button(pending == nil ? "Save" : "Retry") { save(false) }
            .keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 480, height: 520)
    .disabled(busy)
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Saving annotation…").padding(.top, 14) }
    }
    .alert("Delete Annotation?", isPresented: $deleting) {
      Button("Delete", role: .destructive) { save(true) }
      Button("Cancel", role: .cancel) {}
    }
  }
  func save(_ delete: Bool) {
    if let pending {
      send(pending)
      return
    }
    let old = selection.key
    let key = EditKey(book: old.book, route: old.route, row: old.row, criterion: criterion)
    var mark = selection.mark
    mark.note = note
    if points.isEmpty {
      mark.deducted = nil
    } else if let value = Double(points), value.isFinite, value >= 0,
      let questions = model.review.session?.homework.questions, questions.indices.contains(criterion),
      value <= questions[criterion].totalPoints {
      mark.deducted = value
    } else {
      error = "Enter a deduction within the criterion maximum."
      return
    }
    let edit = MarkEdit(
      key: key, position: selection.position,
      expected: selection.position >= 0 ? selection.mark : nil, mark: delete ? nil : mark,
      adjust: adjust)
    let item = PendingMark(route: key.route, edit: edit)
    do { try model.journal.persist(item) } catch {
      self.error = error.localizedDescription
      return
    }
    pending = item
    send(item)
  }
  func send(_ item: PendingMark) {
    busy = true
    Task {
      defer { busy = false }
      do {
        try await model.deliver(item)
        dismiss()
      } catch {
        if let response = error as? ServiceFailure, [400, 404, 409, 422].contains(response.status) {
          do {
            try model.journal.finish(item)
            pending = nil
          } catch {
            self.error = error.localizedDescription
            return
          }
        }
        self.error = error.localizedDescription
      }
    }
  }
}

struct ReportRows: View {
  let rows: [[String: Any]]
  var body: some View {
    if rows.isEmpty { Text("No matching students").foregroundStyle(.secondary) }
    ForEach(rows.indices, id: \.self) { index in
      let row = rows[index]
      let student = row["student"] as? [String: Any] ?? [:]
      let homework = row["homework"] as? [String: Any]
      HStack(spacing: 10) {
        Monogram(name: student["name"] as? String ?? "", size: 26)
        VStack(alignment: .leading, spacing: 1) {
          Text(student["name"] as? String ?? "")
          Text(student["displayId"] as? String ?? "").font(.caption).foregroundStyle(.secondary)
        }
        Spacer()
        if let homework {
          VStack(alignment: .trailing, spacing: 1) {
            let score = (row["score"] as? NSNumber)?.stringValue ?? "—"
            let maximum = (row["max"] as? NSNumber)?.stringValue ?? ""
            Text("\(score) / \(maximum)").monospacedDigit().fontWeight(.medium)
            Text(homework["title"] as? String ?? "").font(.caption).foregroundStyle(.secondary)
          }
        }
      }
      .accessibilityElement(children: .combine)
    }
  }
}
struct CriterionOption: Identifiable {
  let id = UUID()
  var text: String
}
struct CriterionDraft: Identifiable {
  let id = UUID()
  var title = "", prompt = "", points = "10", answer = ""
  var options: [CriterionOption] = []
  var children: [CriterionDraft] = []
  init(question: Question? = nil) {
    if let question = question {
      title = question.title
      prompt = question.description
      points = String(question.totalPoints)
      answer = question.answer ?? ""
      options = (question.options ?? []).map { CriterionOption(text: $0) }
      children = (question.questions ?? []).map { CriterionDraft(question: $0) }
    }
  }
  func json() throws -> [String: Any] {
    guard let value = Double(points), value.isFinite, value >= 0 else {
      throw GraderError("Enter valid criterion points.")
    }
    return [
      "title": title, "description": prompt, "totalPoints": value, "answer": answer,
      "options": options.map(\.text), "questions": try children.map { try $0.json() }
    ]
  }
}
extension Array where Element: Identifiable {
  mutating func store(_ entry: Element) {
    if let index = firstIndex(where: { $0.id == entry.id }) { self[index] = entry } else { append(entry) }
  }
}
private struct RowActions: View {
  let index: Int, count: Int
  let move: (Int) -> Void, remove: () -> Void
  var body: some View {
    HStack(spacing: 2) {
      Button {
        move(-1)
      } label: {
        Label("Move up", systemImage: "chevron.up")
      }.disabled(index == 0)
      Button {
        move(1)
      } label: {
        Label("Move down", systemImage: "chevron.down")
      }.disabled(index + 1 == count)
      Button(role: .destructive, action: remove) {
        Label("Remove", systemImage: "minus.circle.fill")
      }
      .foregroundStyle(.red)
    }
    .labelStyle(.iconOnly).buttonStyle(.borderless)
  }
}
struct CriterionList: View {
  @Binding var items: [CriterionDraft]
  let edit: (CriterionDraft) -> Void
  var body: some View {
    ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
      HStack(spacing: 10) {
        Text("\(index + 1)")
          .font(.caption.monospacedDigit().weight(.semibold))
          .frame(width: 22, height: 22)
          .background(.tint.opacity(0.15), in: Circle())
          .foregroundStyle(.tint)
        Button {
          edit(item)
        } label: {
          VStack(alignment: .leading, spacing: 1) {
            Text(item.title.isEmpty ? "Untitled criterion" : item.title)
              .foregroundStyle(item.title.isEmpty ? .secondary : .primary)
            if !item.children.isEmpty {
              Text("\(item.children.count) subquestions").font(.caption).foregroundStyle(.secondary)
            }
          }
          .frame(maxWidth: .infinity, alignment: .leading)
          .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(item.title.isEmpty ? "Untitled criterion" : item.title)
        Text(item.points + " pts").font(.callout.monospacedDigit()).foregroundStyle(.secondary)
        RowActions(
          index: index, count: items.count, move: { items.swapAt(index, index + $0) },
          remove: { items.removeAll { $0.id == item.id } })
      }
    }
    Button("Add Criterion…", systemImage: "plus.circle.fill") { edit(CriterionDraft()) }
  }
}
struct CriterionSheet: View {
  @State var draft: CriterionDraft
  let save: (CriterionDraft) -> Void
  @State private var child: CriterionDraft?
  @State private var error = ""
  @Environment(\.dismiss) var dismiss
  var body: some View {
    NavigationStack {
      Form {
        Section("Criterion") {
          TextField("Title", text: $draft.title)
          TextField("Points", text: $draft.points)
          TextField("Prompt", text: $draft.prompt, axis: .vertical).lineLimit(2...6)
          TextField("Answer", text: $draft.answer, axis: .vertical).lineLimit(1...6)
        }
        Section {
          ForEach($draft.options) { $option in
            if let index = draft.options.firstIndex(where: { $0.id == option.id }) {
              HStack {
                TextField("Option \(index+1)", text: $option.text, axis: .vertical)
                RowActions(
                  index: index, count: draft.options.count, move: { draft.options.swapAt(index, index + $0) },
                  remove: { draft.options.removeAll { $0.id == option.id } })
              }
            }
          }
          Button("Add Option", systemImage: "plus.circle.fill") {
            draft.options.append(CriterionOption(text: ""))
          }
        } header: {
          Text("Options")
        } footer: {
          Text("For multiple-choice questions.")
        }
        Section("Subquestions") { CriterionList(items: $draft.children) { child = $0 } }
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .navigationTitle(draft.title.isEmpty ? "New Criterion" : "Edit Criterion")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Done") {
            do {
              _ = try draft.json()
              save(draft)
              dismiss()
            } catch { self.error = error.localizedDescription }
          }
          .keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 520, height: 600)
    .sheet(item: $child) { item in CriterionSheet(draft: item) { draft.children.store($0) } }
  }
}
struct StudentEdit: Identifiable {
  let id = UUID()
  let values: [String: Any]
  let classID: Int?
}
struct StudentSheet: View {
  @ObservedObject var model: Workspace
  let original: [String: Any]
  let classID: Int?
  let onSave: () -> Void
  @State private var fields: [String: String] = [:]
  @State private var history: [StudentSubmission] = []
  @State private var impact: [String: Int] = [:]
  @State private var error = ""
  @State private var delete = false
  @State private var busy = false
  @Environment(\.dismiss) var dismiss
  private func field(_ key: String) -> Binding<String> {
    Binding(get: { fields[key] ?? "" }, set: { fields[key] = $0 })
  }
  var body: some View {
    NavigationStack {
      Form {
        Section {
          HStack(spacing: 14) {
            Monogram(name: fields["name"] ?? "", size: 48)
            VStack(alignment: .leading, spacing: 2) {
              Text(fields["name"] ?? "").font(.title3.weight(.semibold))
              Text(fields["email"] ?? "").font(.callout).foregroundStyle(.secondary)
            }
          }
          .padding(.vertical, 4)
        }
        Section("Identity") {
          if let classID {
            LabeledContent("Student ID", value: fields["studentId"] ?? "")
            Text("Changes apply only to \(model.courses.first { $0.id == classID }?.label ?? "this class").")
              .font(.callout).foregroundStyle(.secondary)
          } else {
            TextField("Student ID", text: field("studentId"))
          }
          TextField("Display name", text: field("name"))
          TextField("First name", text: field("firstName"))
          TextField("Last name", text: field("lastName"))
        }
        Section("Contact") {
          TextField("Email", text: field("email"))
        }
        if !history.isEmpty {
          Section("Grade History") {
            ForEach(history, id: \.homework.route) { entry in
              LabeledContent(entry.homework.name) { Text(entry.scoreText).monospacedDigit() }
            }
          }
        }
        if classID == nil {
          Section {
            Button("Delete Student…", systemImage: "trash", role: .destructive) {
              Task {
                do {
                  guard let client = model.client else { return }
                  impact = try await client.get(studentPath + "/impact", generation: model.generation)
                  delete = true
                } catch { self.error = error.localizedDescription }
              }
            }
            .foregroundStyle(.red)
          }
        }
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .navigationTitle("Edit Student")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Save") { save(false) }
            .disabled((fields["name"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 480, height: 600)
    .disabled(busy)
    .onAppear { fields = original.compactMapValues { $0 as? String } }
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Updating student…").padding(.top, 14) }
    }
    .alert("Delete Student?", isPresented: $delete) {
      Button("Delete", role: .destructive) { save(true) }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("This affects \(impact["classes"] ?? 0) classes and \(impact["grades"] ?? 0) grades.")
    }
    .task {
      do {
        guard let client = model.client else { return }
        let entries = try await client.studentSubmissions(
          original["studentId"] as? String ?? "", generation: model.generation)
        history = entries.filter { classID == nil || $0.homework.classId == classID }
      } catch { self.error = error.localizedDescription }
    }
  }
  var studentPath: String {
    let base = classID.map { "/api/classes/\($0)" } ?? "/api"
    return base + "/students/" + segment(original["studentId"] as? String ?? "")
  }
  func save(_ remove: Bool) {
    busy = true
    Task {
      defer { busy = false }
      do {
        if remove {
          try await model.action(studentPath + "/delete", values: impact, delete: true)
        } else {
          try await model.action(
            studentPath, values: ["original": original, "student": fields], method: "PUT")
        }
        onSave()
        dismiss()
      } catch { self.error = error.localizedDescription }
    }
  }
}
struct MatchDraft: Identifiable {
  let id = UUID()
  let data: [String: Any]
}
struct MatchSheet: View {
  @ObservedObject var model: Workspace
  let route: String, match: MatchDraft, onSave: () -> Void
  @State private var matches: [String: Int] = [:]
  @State private var error = ""
  @State private var busy = false
  @Environment(\.dismiss) var dismiss
  private var unresolved: [[String: String]] { match.data["unresolved"] as? [[String: String]] ?? [] }
  private var members: [[String: String]] { match.data["members"] as? [[String: String]] ?? [] }
  var body: some View {
    NavigationStack {
      Form {
        Section {
          ForEach(unresolved.indices, id: \.self) { index in
            let entry = unresolved[index]
            let id = entry["studentId"] ?? ""
            Picker(
              selection: Binding(get: { matches[id] ?? -1 }, set: { matches[id] = $0 })
            ) {
              Text("Unmatched").tag(-1)
              ForEach(Array(members.enumerated()), id: \.offset) { index, member in
                Text(member["name"] ?? "").tag(index)
              }
            } label: {
              HStack(spacing: 10) {
                Monogram(name: entry["name"] ?? id, size: 24)
                Text(entry["name"] ?? id)
              }
            }
            .accessibilityLabel(entry["name"] ?? id)
          }
        } header: {
          Text("Unmatched Submissions")
        } footer: {
          Text("Pair each submission with the student who handed it in.")
        }
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .navigationTitle("Match Submissions")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Save Matches") {
            busy = true
            Task {
              defer { busy = false }
              do {
                try await model.action(route + "/source/confirm", values: ["matches": matches])
                dismiss()
                onSave()
              } catch { self.error = error.localizedDescription }
            }
          }
          .keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 500, height: 560)
    .disabled(busy)
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Saving matches…").padding(.top, 14) }
    }
    .onAppear { matches = match.data["matches"] as? [String: Int] ?? [:] }
  }
}
