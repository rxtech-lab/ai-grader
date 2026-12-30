import GraderKit
import SwiftUI

private func signedPoints(_ value: Double) -> String {
  value.formatted(.number.sign(strategy: .always()).precision(.fractionLength(0...2)))
}

struct AdjustmentCard: View {
  let record: GraderKit.Record
  let edit: () -> Void

  var body: some View {
    let points = record.adjustment ?? 0
    VStack(alignment: .leading, spacing: 6) {
      HStack {
        Label("Adjustment", systemImage: "plusminus.circle").font(.headline)
        Spacer()
        if points != 0 {
          Text(signedPoints(points)).monospacedDigit().bold()
            .foregroundStyle(points > 0 ? Color.green : .orange)
        }
        Button(points == 0 ? "Adjust Points…" : "Edit…", action: edit)
          .accessibilityIdentifier("adjust-points")
      }
      if let reason = record.adjustmentReason, !reason.isEmpty {
        Text(reason).font(.callout).foregroundStyle(.secondary)
      }
    }
    .padding(14)
    .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: 12))
  }
}

struct AdjustmentTarget: Identifiable {
  let row: Row
  let snapshot: Snapshot
  let generation: String
  var id: String { row.id }
}

struct AdjustmentSheet: View {
  @ObservedObject var model: Workspace
  let target: AdjustmentTarget
  @Environment(\.dismiss) private var dismiss
  @State private var selected: Set<String>
  @State private var search = ""
  @State private var kind: Kind
  @State private var amount: String
  @State private var reason: String
  @State private var saving = false
  @State private var error: String?

  private enum Kind: String, CaseIterable { case deduct = "Deduct", bonus = "Bonus", clear = "Clear" }

  init(model: Workspace, target: AdjustmentTarget) {
    self.model = model
    self.target = target
    let record = target.snapshot.records[target.row.record]
    let value = record.adjustment ?? 0
    _selected = State(initialValue: [target.id])
    _kind = State(initialValue: value > 0 ? .bonus : .deduct)
    _amount = State(initialValue: value == 0 ? "" : abs(value).formatted(.number.grouping(.never)))
    _reason = State(initialValue: record.adjustmentReason ?? "")
  }

  private var points: Double? {
    if kind == .clear { return 0 }
    let separator = Locale.current.decimalSeparator ?? "."
    let text = amount.replacingOccurrences(of: separator, with: ".")
    guard text.wholeMatch(of: #/[0-9]+(?:\.[0-9]{1,2})?/#) != nil,
      let value = Double(text), value > 0, value <= 1e12 else { return nil }
    return kind == .deduct ? -value : value
  }

  private var rows: [Row] {
    target.snapshot.rows.filter { row in
      row.kind != "group" && target.snapshot.records.indices.contains(row.record)
        && (search.isEmpty || row.name.localizedCaseInsensitiveContains(search)
          || studentID(row).localizedCaseInsensitiveContains(search))
    }
  }

  private func studentID(_ row: Row) -> String {
    row.rosterStudent?["displayId"] ?? row.displayId
  }

  var body: some View {
    NavigationStack {
      VStack(alignment: .leading, spacing: 14) {
        Text(target.snapshot.homework.name).font(.headline).lineLimit(1)
        HStack {
          Picker("Adjustment", selection: $kind) {
            ForEach(Kind.allCases, id: \.self) { Text($0.rawValue).tag($0) }
          }
          .pickerStyle(.segmented).labelsHidden()
          if kind != .clear {
            TextField("Points", text: $amount).frame(width: 95).multilineTextAlignment(.trailing)
            Text("pts").foregroundStyle(.secondary)
          }
        }
        if kind != .clear { TextField("Reason (optional)", text: $reason) }
        Text("Replaces each selected student’s adjustment after scaling to the homework total."
          + " Scores can exceed full marks and stop at zero.")
          .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        students
      }
      .padding(20)
      .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
      .navigationTitle("Adjust Points")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button(kind == .clear ? "Clear Adjustments" : "Apply") { save() }
            .disabled(selected.isEmpty || points == nil || model.review.gradingActive)
            .keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 560, height: 560)
    .disabled(saving)
    .interactiveDismissDisabled(saving)
    .overlay { if saving { StatusOverlay(text: "Updating points…") } }
    .alert("Couldn’t Adjust Points", isPresented: .init(get: { error != nil }, set: { if !$0 { error = nil } })) {
      Button("OK") { error = nil }
    } message: { Text(error ?? "") }
  }

  private var students: some View {
    let visible = rows
    return VStack(spacing: 8) {
      HStack {
        Text("\(selected.count) selected").font(.headline)
        Spacer()
        Button(search.isEmpty ? "Select All" : "Select Matches") { selected.formUnion(visible.map(\.id)) }
        Button("Deselect All") { selected.removeAll() }
      }
      TextField("Search by name or student ID", text: $search)
      List(visible) { row in
        let record = target.snapshot.records[row.record]
        let checked = selected.contains(row.id)
        HStack {
          Toggle(isOn: Binding(get: { checked }, set: { value in
            if value { selected.insert(row.id) } else { selected.remove(row.id) }
          })) {
            VStack(alignment: .leading) {
              Text(row.name).lineLimit(1)
              Text(studentID(row)).font(.caption).foregroundStyle(.secondary)
            }
          }.toggleStyle(.checkbox)
          Spacer()
          if let value = record.adjustment, value != 0 {
            Text(signedPoints(value)).font(.caption).foregroundStyle(.secondary)
          }
          preview(record, selected: checked)
        }
        .padding(.vertical, 4)
      }
      .overlay { if visible.isEmpty { Text("No matching students").foregroundStyle(.secondary) } }
      .clipShape(RoundedRectangle(cornerRadius: 10))
    }
  }

  private func preview(_ record: GraderKit.Record, selected: Bool) -> some View {
    let grades = Dictionary(uniqueKeysWithValues: record.grades.map { ($0.index, $0.score) })
    func score(_ adjustment: Double) -> String {
      let scores = ReviewScores(grades, homework: target.snapshot.homework, displayTotal: nil, adjustment: adjustment)
      return scores.final.formatted(.number.precision(.fractionLength(0...2)))
    }
    return HStack {
      Text(score(record.adjustment ?? 0))
      if selected, let points {
        Image(systemName: "arrow.right").font(.caption).foregroundStyle(.secondary)
        Text(score(points)).bold().foregroundStyle(Color.accentColor)
      }
    }.monospacedDigit()
  }

  private func save() {
    guard let points, !selected.isEmpty else { return }
    let route = target.snapshot.homework.route
    guard model.generation == target.generation, model.activeRoute == route,
      model.review.session?.generation == target.snapshot.generation else {
      error = "The homework changed. Reopen Adjust Points."
      return
    }
    saving = true
    Task {
      defer { saving = false }
      do {
        try await model.action(route + "/adjustments", values: [
          "studentIds": selected.sorted(), "points": points, "reason": kind == .clear ? "" : reason
        ])
        dismiss()
      } catch { self.error = error.localizedDescription }
    }
  }
}
