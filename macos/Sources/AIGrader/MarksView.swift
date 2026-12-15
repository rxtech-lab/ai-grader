import AppKit
import GraderKit
import SwiftUI

extension MarksTable {
  /// Asks for a destination and writes the file. Returns nil when the user cancels.
  @MainActor func save(_ choice: ExportChoice, started: () -> Void) async throws -> URL? {
    var name = title
    if let index = choice.sheet, sheets.indices.contains(index), sheets.count > 1 {
      name += " - " + sheets[index].name
    }
    name = name.components(separatedBy: CharacterSet(charactersIn: "/:\\")).joined(separator: "-")
    guard let url = await choosePath(save: true, name: name + "." + choice.format.rawValue) else { return nil }
    started()
    let file: Data
    switch choice.format {
    case .pdf:
      file = report.isCustom
        ? try MarksPDF.data(title: title, sheets: sheets) : try MarksPDF.data(title: title, report: report)
    case .csv where choice.sheet != nil:
      guard let index = choice.sheet, sheets.indices.contains(index), let csv = sheets[index].csv else {
        throw GraderError("This export is unavailable.")
      }
      file = csv
    default:
      guard let saved = files[choice.format.rawValue] else { throw GraderError("This export is unavailable.") }
      file = saved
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

/// A file format and, for a CSV of a workbook, the sheet to write.
struct ExportChoice {
  let format: ExportFormat
  var sheet: Int?
}

/// The file formats offered by every Export menu. CSV holds one sheet, so a
/// workbook offers a CSV of each sheet.
private struct ExportFormats: View {
  let sheets: [MarksGrid]
  let export: (ExportChoice) -> Void
  var body: some View {
    ForEach(ExportFormat.allCases) { format in
      if format == .csv && sheets.count > 1 {
        Menu("CSV", systemImage: format.symbol) {
          ForEach(Array(sheets.enumerated()), id: \.offset) { index, sheet in
            Button(sheet.name + "…") { export(ExportChoice(format: .csv, sheet: index)) }
          }
        }
      } else if format == .xlsx && sheets.count > 1 {
        Button("Excel Workbook…", systemImage: format.symbol) { export(ExportChoice(format: format)) }
      } else {
        Button(format.title, systemImage: format.symbol) { export(ExportChoice(format: format)) }
      }
    }
  }
}

/// Worksheet cells in a scrolling grid with a pinned header row.
private struct GridTable: View {
  let sheet: MarksGrid
  var rows: [Int]
  var compact = false

  var body: some View {
    let widths = sheet.widths()
    ScrollView(compact ? .horizontal : [.horizontal, .vertical]) {
      LazyVStack(alignment: .leading, spacing: 0, pinnedViews: compact ? [] : [.sectionHeaders]) {
        Section {
          ForEach(rows, id: \.self) { index in
            line(sheet.cells[index], widths: widths, header: false)
            Divider()
          }
        } header: {
          VStack(spacing: 0) {
            line(sheet.columns.map(MarksGrid.Cell.text), widths: widths, header: true)
            Divider()
          }
          .background(.background)
        }
      }
      .padding(.horizontal, compact ? 16 : 12)
    }
    .scrollIndicators(compact ? .never : .automatic)
  }

  private func line(_ cells: [MarksGrid.Cell], widths: [Double], header: Bool) -> some View {
    HStack(spacing: 12) {
      ForEach(Array(widths.enumerated()), id: \.offset) { column, width in
        let cell = column < cells.count ? cells[column] : .text("")
        Text(cell.text)
          .font(header ? .callout.weight(.semibold) : .callout)
          .foregroundStyle(header ? .secondary : .primary)
          .monospacedDigit()
          .lineLimit(1)
          .truncationMode(.tail)
          .help(cell.text)
          .frame(width: width, alignment: !header && cell.isNumber ? .trailing : .leading)
      }
    }
    .padding(.vertical, compact ? 7 : 6)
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
        let points = Text(score.markText).fontWeight(.semibold)
        let maximum = Text(" / " + row.max.markText).foregroundStyle(.secondary)
        Text("\(points)\(maximum)")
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
  let export: (ExportChoice) -> Void
  let saveRecipe: () -> Void
  private static let preview = 5
  private var report: MarksReport { table.report }
  /// The first sheet, when the layout is custom and shown as written.
  private var grid: MarksGrid? { report.isCustom ? table.sheets.first : nil }
  private var rowCount: Int { grid?.cells.count ?? report.rows.count }

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      header.padding(16)
      if rowCount == 0 {
        Divider()
        Text("No matching students").foregroundStyle(.secondary)
          .frame(maxWidth: .infinity).padding(24)
      } else {
        if let summary = report.summary, summary.varies {
          statistics(summary).padding(.horizontal, 16).padding(.bottom, 16)
        }
        if let grid {
          Divider()
          GridTable(sheet: grid, rows: Array(grid.cells.indices.prefix(Self.preview)), compact: true)
        } else {
          ForEach(report.rows.prefix(Self.preview)) { row in
            Divider()
            rowView(row).padding(.horizontal, 16).padding(.vertical, 9)
          }
        }
        Divider()
        Button(action: showAll) {
          HStack {
            Text(rowCount > Self.preview || table.sheets.count > 1 ? showAllTitle : "Open table")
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

  private var showAllTitle: String {
    table.sheets.count > 1 ? "Show all \(table.sheets.count) sheets" : "Show all \(rowCount)"
  }

  private var subtitle: String {
    let sheets = table.sheets
    guard sheets.count > 1 else { return report.subtitle() }
    return "\(sheets.count) sheets · " + sheets.map(\.name).joined(separator: ", ")
  }

  private var header: some View {
    HStack(alignment: .top, spacing: 8) {
      VStack(alignment: .leading, spacing: 2) {
        Text(table.title).font(.headline)
        Text(subtitle).font(.callout).foregroundStyle(.secondary).lineLimit(2)
      }
      Spacer(minLength: 12)
      Menu {
        Section {
          ExportFormats(sheets: table.sheets, export: export)
            .disabled(table.sheets.allSatisfy(\.cells.isEmpty) && report.rows.isEmpty)
        }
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

/// The complete table, with search, sheets, and export. Standard sheets sort by column.
struct MarksSheet: View {
  let table: MarksTable
  let onSave: (URL) -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var query = ""
  // Empty until the instructor sorts a column, which keeps the exported order.
  @State private var order: [KeyPathComparator<MarksReport.Entry>] = []
  @State private var selected = 0
  @State private var saving = false
  @State private var error = ""

  /// The selected worksheet, or nil for a chat saved before workbooks.
  private var sheet: MarksGrid? {
    table.sheets.indices.contains(selected) ? table.sheets[selected] : nil
  }
  private var report: MarksReport { sheet?.report ?? table.report }
  private var grid: MarksGrid? { sheet.flatMap { $0.custom ? $0 : nil } }
  private var rows: [MarksReport.Entry] { report.matching(query).sorted(using: order) }
  private var gridRows: [Int] { grid?.matching(query) ?? [] }
  private var shown: Int { grid == nil ? rows.count : gridRows.count }
  private var total: Int { grid?.cells.count ?? report.rows.count }

  var body: some View {
    NavigationStack {
      VStack(spacing: 0) {
        HStack(spacing: 12) {
          if table.sheets.count > 1 { sheetPicker }
          search
        }
        .padding(12)
        Group {
          if let grid {
            GridTable(sheet: grid, rows: gridRows)
          } else if report.rosterOnly {
            roster
          } else {
            marks
          }
        }
        .overlay {
          if shown == 0 {
            if query.isEmpty {
              ContentUnavailableView("No Rows", systemImage: "tablecells", description: Text("This sheet is empty."))
            } else {
              ContentUnavailableView.search(text: query)
            }
          }
        }
      }
      .navigationTitle(table.title)
      .navigationSubtitle("\(shown) of \(total) rows")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Menu("Export") { ExportFormats(sheets: table.sheets, export: save) }.disabled(saving)
        }
      }
    }
    .sheetFrame(width: 860, height: 620)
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
    .onChange(of: selected) { order = [] }
  }

  private var sheetPicker: some View {
    Picker("Sheet", selection: $selected) {
      ForEach(Array(table.sheets.enumerated()), id: \.offset) { index, sheet in
        Text(sheet.name).tag(index)
      }
    }
    .labelsHidden()
    .fixedSize()
    .help("Choose a sheet of the workbook")
  }

  // A macOS sheet has no toolbar search field.
  private var search: some View {
    HStack(spacing: 8) {
      Image(systemName: "magnifyingglass").foregroundStyle(.secondary).accessibilityHidden(true)
      TextField("Search", text: $query, prompt: Text("Search students")).textFieldStyle(.plain)
    }
    .padding(.horizontal, 12).padding(.vertical, 8)
    .background(.primary.opacity(0.07), in: Capsule())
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

  private func save(_ choice: ExportChoice) {
    Task {
      defer { saving = false }
      do {
        guard let url = try await table.save(choice, started: { saving = true }) else { return }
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
