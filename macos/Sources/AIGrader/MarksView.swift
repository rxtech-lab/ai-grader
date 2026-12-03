import AppKit
import GraderKit
import SwiftUI

/// Student marks shown by the assistant, with the files that export exactly these rows.
struct MarksTable: Identifiable {
  let id = UUID()
  let title: String
  let plan: [String: Any]
  let report: MarksReport
  private let files: [String: Data]

  private struct Response: Decodable {
    let report: MarksReport
    let files: [String: Data]
  }

  init(title: String, plan: [String: Any], data: Data) throws {
    let response = try JSONDecoder().decode(Response.self, from: data)
    self.title = title.isEmpty ? "Student marks" : title
    self.plan = plan
    report = response.report
    files = response.files
  }

  /// Asks for a destination and writes the file. Returns nil when the user cancels.
  @MainActor func save(_ format: ExportFormat, started: () -> Void) async throws -> URL? {
    let name = title.components(separatedBy: CharacterSet(charactersIn: "/:\\")).joined(separator: "-")
    guard let url = await choosePath(save: true, name: name + "." + format.rawValue) else { return nil }
    started()
    let file: Data
    if format == .pdf {
      file = try MarksPDF.data(title: title, report: report)
    } else if let saved = files[format.rawValue] {
      file = saved
    } else {
      throw GraderError("This export is unavailable.")
    }
    try await Task.detached { try file.write(to: url, options: .atomic) }.value
    return url
  }
}

enum ExportFormat: String, CaseIterable, Identifiable {
  case csv, xlsx, pdf
  var id: Self { self }
  var title: String {
    switch self {
    case .csv: return "CSV…"
    case .xlsx: return "Excel…"
    case .pdf: return "PDF…"
    }
  }
  var symbol: String {
    switch self {
    case .csv: return "doc.plaintext"
    case .xlsx: return "tablecells"
    case .pdf: return "doc.richtext"
    }
  }
}

/// The file formats offered by every Export menu.
private struct ExportFormats: View {
  let export: (ExportFormat) -> Void
  var body: some View {
    ForEach(ExportFormat.allCases) { format in
      Button(format.title, systemImage: format.symbol) { export(format) }
    }
  }
}

/// A score with a bar showing the share of the maximum.
private struct MarkMeter: View {
  let row: MarksReport.Entry
  var body: some View {
    HStack(spacing: 10) {
      if let score = row.score {
        GeometryReader { geometry in
          Capsule().fill(.tint.opacity(0.2))
            .overlay(alignment: .leading) {
              Capsule().fill(.tint)
                .frame(width: geometry.size.width * min(max(row.fraction ?? 0, 0), 1))
            }
        }
        .frame(width: 84, height: 6)
        .accessibilityHidden(true)
        Text("\(Text(score.markText).fontWeight(.semibold))\(Text(" / " + row.max.markText).foregroundStyle(.secondary))")
          .monospacedDigit()
          .lineLimit(1)
          .frame(width: 96, alignment: .trailing)
      } else {
        Text("Ungraded").foregroundStyle(.secondary)
      }
    }
    .help(row.fraction.map { $0.formatted(.percent.precision(.fractionLength(0...1))) } ?? "No score yet")
  }
}

/// The summary and first rows of a marks table, shown inside the conversation.
struct MarksCard: View {
  let table: MarksTable
  let showAll: () -> Void
  let export: (ExportFormat) -> Void
  let saveRecipe: () -> Void
  private static let preview = 5
  private var report: MarksReport { table.report }

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      header.padding(16)
      if report.rows.isEmpty {
        Divider()
        Text("No matching students").foregroundStyle(.secondary)
          .frame(maxWidth: .infinity).padding(24)
      } else {
        if let summary = report.summary, summary.varies {
          statistics(summary).padding(.horizontal, 16).padding(.bottom, 16)
        }
        ForEach(report.rows.prefix(Self.preview)) { row in
          Divider()
          rowView(row).padding(.horizontal, 16).padding(.vertical, 9)
        }
        Divider()
        Button(action: showAll) {
          HStack {
            Text(report.rows.count > Self.preview ? "Show all \(report.rows.count)" : "Open table")
            Spacer()
            Image(systemName: "arrow.up.left.and.arrow.down.right")
          }
          .padding(.horizontal, 16).padding(.vertical, 11)
          .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(.tint)
      }
    }
    .cardSurface()
  }

  private var header: some View {
    HStack(alignment: .top, spacing: 8) {
      VStack(alignment: .leading, spacing: 2) {
        Text(table.title).font(.headline)
        Text(report.subtitle()).font(.callout).foregroundStyle(.secondary).lineLimit(2)
      }
      Spacer(minLength: 12)
      Menu {
        Section { ExportFormats(export: export).disabled(report.rows.isEmpty) }
        Section {
          Button("Save Export Recipe…", systemImage: "bookmark", action: saveRecipe)
        }
      } label: {
        PillLabel(title: "Export", symbol: "square.and.arrow.down")
      }
      .pillMenu()
      .help("Export these marks")
    }
  }

  private func statistics(_ summary: MarksSummary) -> some View {
    HStack(spacing: 10) {
      tile("Average", summary.average)
      tile("Lowest", summary.lowest)
      tile("Highest", summary.highest)
      tile("Full marks", "\(summary.fullMarks) of \(summary.scored)")
    }
  }

  private func tile(_ label: String, _ value: String) -> some View {
    VStack(alignment: .leading, spacing: 3) {
      Text(label).font(.caption).foregroundStyle(.secondary)
      Text(value).font(.title3.weight(.semibold)).lineLimit(1).minimumScaleFactor(0.7)
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(.horizontal, 12).padding(.vertical, 9)
    .background(.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
    .accessibilityElement(children: .combine)
  }

  private func rowView(_ row: MarksReport.Entry) -> some View {
    HStack(spacing: 10) {
      Monogram(name: row.name, size: 28)
      VStack(alignment: .leading, spacing: 1) {
        Text(row.name).lineLimit(1)
        Text(detail(row)).font(.caption).foregroundStyle(.secondary).lineLimit(1)
      }
      Spacer(minLength: 12)
      if report.rosterOnly {
        Text(row.email).foregroundStyle(.secondary).lineLimit(1)
      } else {
        MarkMeter(row: row)
      }
    }
    .accessibilityElement(children: .combine)
  }

  private func detail(_ row: MarksReport.Entry) -> String {
    let homework = report.homeworkTitles.count > 1 ? row.homeworkTitle : ""
    return [row.displayId, homework].filter { !$0.isEmpty }.joined(separator: " · ")
  }
}

/// The complete table, with sorting, search, and export.
struct MarksSheet: View {
  let table: MarksTable
  let onSave: (URL) -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var query = ""
  // Empty until the instructor sorts a column, which keeps the exported order.
  @State private var order: [KeyPathComparator<MarksReport.Entry>] = []
  @State private var saving = false
  @State private var error = ""

  private var rows: [MarksReport.Entry] { table.report.matching(query).sorted(using: order) }

  var body: some View {
    NavigationStack {
      VStack(spacing: 0) {
        search
        Group {
          if table.report.rosterOnly { roster } else { marks }
        }
        .overlay {
          if rows.isEmpty { ContentUnavailableView.search(text: query) }
        }
      }
      .navigationTitle(table.title)
      .navigationSubtitle("\(rows.count) of \(table.report.rows.count) rows")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Menu("Export") { ExportFormats(export: save) }.disabled(saving)
        }
      }
    }
    .sheetFrame(width: 820, height: 600)
    .overlay(alignment: .top) {
      if saving { StatusOverlay(text: "Saving export…").padding(.top, 14) }
    }
    .alert(
      "Couldn’t Save Export",
      isPresented: Binding(get: { !error.isEmpty }, set: { if !$0 { error = "" } })
    ) {
      Button("OK") { error = "" }
    } message: {
      Text(error)
    }
  }

  // A macOS sheet has no toolbar search field.
  private var search: some View {
    HStack(spacing: 8) {
      Image(systemName: "magnifyingglass").foregroundStyle(.secondary).accessibilityHidden(true)
      TextField("Search", text: $query, prompt: Text("Search students")).textFieldStyle(.plain)
    }
    .padding(.horizontal, 12).padding(.vertical, 8)
    .background(.primary.opacity(0.07), in: Capsule())
    .padding(12)
  }

  private var marks: some View {
    Table(rows, sortOrder: $order) {
      TableColumn("Student", value: \.name) { row in student(row) }.width(min: 150, ideal: 190)
      TableColumn("ID", value: \.displayId) { Text($0.displayId).monospacedDigit() }
        .width(min: 70, ideal: 80)
      TableColumn("Homework", value: \.homeworkTitle) { row in
        Text(row.homeworkTitle).lineLimit(1).help(row.courseLabel)
      }
      .width(min: 90, ideal: 130)
      TableColumn("Mark", value: \.rank) { MarkMeter(row: $0) }.width(min: 192, ideal: 192)
      TableColumn("Status", value: \.status) { Text($0.status).foregroundStyle(.secondary) }
        .width(min: 70, ideal: 80)
    }
  }

  private var roster: some View {
    Table(rows, sortOrder: $order) {
      TableColumn("Student", value: \.name) { row in student(row) }.width(min: 160, ideal: 220)
      TableColumn("ID", value: \.displayId) { Text($0.displayId).monospacedDigit() }
        .width(min: 70, ideal: 90)
      TableColumn("Email", value: \.email).width(min: 140, ideal: 220)
      TableColumn("Class", value: \.courseLabel).width(min: 100, ideal: 160)
    }
  }

  private func student(_ row: MarksReport.Entry) -> some View {
    HStack(spacing: 8) {
      Monogram(name: row.name, size: 24)
      Text(row.name).lineLimit(1)
    }
    .padding(.vertical, 3)
  }

  private func save(_ format: ExportFormat) {
    Task {
      defer { saving = false }
      do {
        guard let url = try await table.save(format, started: { saving = true }) else { return }
        dismiss()
        onSave(url)
      } catch { self.error = error.localizedDescription }
    }
  }
}

/// Confirms a saved export and offers to reveal it.
struct SavedOverlay: View {
  let url: URL
  var body: some View {
    HStack(spacing: 10) {
      Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
      Text("Saved \(url.lastPathComponent)").font(.callout.weight(.medium)).lineLimit(1)
        .truncationMode(.middle)
      Button("Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting([url]) }
        .buttonStyle(.link)
    }
    .padding(.horizontal, 18).padding(.vertical, 11)
    .glassCapsule()
    .transition(.move(edge: .top).combined(with: .opacity))
  }
}
