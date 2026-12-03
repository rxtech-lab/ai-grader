import AppKit
import GraderKit
import SwiftUI

/// Lays out a marks table on printable pages. Drawing natively gives names in any script a system font.
@MainActor enum MarksPDF {
  fileprivate static let margin: CGFloat = 42
  fileprivate static let rowHeight: CGFloat = 24
  private static let heading: CGFloat = 112
  private static let chrome: CGFloat = 56  // Column titles and the page footer.

  static func data(title: String, report: MarksReport) throws -> Data {
    let paper = NSPrintInfo.shared.paperSize
    let body = paper.height - 2 * margin - chrome
    let pages = paginate(
      report.rows, first: max(1, Int((body - heading) / rowHeight)), rest: max(1, Int(body / rowHeight)))
    let data = NSMutableData()
    var box = CGRect(origin: .zero, size: paper)
    let info = [kCGPDFContextTitle: title] as CFDictionary
    guard let consumer = CGDataConsumer(data: data),
      let context = CGContext(consumer: consumer, mediaBox: &box, info)
    else { throw GraderError("Could not create the PDF.") }
    for (index, rows) in pages.enumerated() {
      let page = MarksPage(
        title: title, report: report, rows: rows, number: index + 1, count: pages.count)
      let renderer = ImageRenderer(
        content: page.frame(width: paper.width, height: paper.height).environment(\.colorScheme, .light))
      renderer.render { _, draw in
        context.beginPDFPage(nil)
        draw(context)
        context.endPDFPage()
      }
    }
    context.closePDF()
    return data as Data
  }

  private static func paginate(
    _ rows: [MarksReport.Entry], first: Int, rest: Int
  ) -> [[MarksReport.Entry]] {
    var pages = [Array(rows.prefix(first))]
    var start = first
    while start < rows.count {
      pages.append(Array(rows[start..<min(start + rest, rows.count)]))
      start += rest
    }
    return pages
  }
}

private struct MarksPage: View {
  let title: String
  let report: MarksReport
  let rows: [MarksReport.Entry]
  let number, count: Int
  private var manyHomeworks: Bool { report.homeworkTitles.count > 1 }

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      if number == 1 { heading }
      columns(["Student", "ID", report.rosterOnly ? "Email" : "Homework", "Mark", "Status"])
        .font(.system(size: 9, weight: .semibold))
        .foregroundStyle(.gray)
      rule(0.45)
      ForEach(rows) { row in
        rowView(row)
        rule(0.1)
      }
      Spacer(minLength: 0)
      HStack {
        Text(title).lineLimit(1)
        Spacer()
        Text("Page \(number) of \(count)")
      }
      .font(.system(size: 8)).foregroundStyle(.gray)
    }
    .padding(MarksPDF.margin)
    .foregroundStyle(.black)
    .background(.white)
  }

  private var heading: some View {
    VStack(alignment: .leading, spacing: 4) {
      Text(title).font(.system(size: 20, weight: .bold)).lineLimit(1).minimumScaleFactor(0.6)
      Text(report.subtitle(withCourse: true)).font(.system(size: 10)).foregroundStyle(.gray).lineLimit(1)
      if let summary = report.summary, summary.varies {
        HStack(spacing: 32) {
          statistic("Average", summary.average)
          statistic("Lowest", summary.lowest)
          statistic("Highest", summary.highest)
          statistic("Full marks", "\(summary.fullMarks) of \(summary.scored)")
        }
        .padding(.top, 10)
      }
    }
    .frame(height: 100, alignment: .topLeading)
    .padding(.bottom, 12)
  }

  // The renderer rounds thinner lines away.
  private func rule(_ opacity: Double) -> some View {
    Rectangle().fill(.black.opacity(opacity)).frame(height: 1)
  }

  private func statistic(_ label: String, _ value: String) -> some View {
    VStack(alignment: .leading, spacing: 1) {
      Text(label).font(.system(size: 8)).foregroundStyle(.gray)
      Text(value).font(.system(size: 14, weight: .semibold))
    }
  }

  private func columns(_ titles: [String]) -> some View {
    layout {
      Text(titles[0])
    } id: {
      Text(titles[1])
    } detail: {
      Text(titles[2])
    } mark: {
      Text(titles[3])
    } status: {
      Text(titles[4])
    }
  }

  private func rowView(_ row: MarksReport.Entry) -> some View {
    layout {
      Text(row.name).fontWeight(.medium)
    } id: {
      Text(row.displayId).monospacedDigit()
    } detail: {
      Text(report.rosterOnly ? row.email : row.homeworkTitle)
    } mark: {
      Text(row.score.map { "\($0.markText) / \(row.max.markText)" } ?? "—").monospacedDigit()
    } status: {
      Text(row.status).foregroundStyle(.gray)
    }
    .font(.system(size: 10))
  }

  private func layout(
    @ViewBuilder name: () -> some View, @ViewBuilder id: () -> some View,
    @ViewBuilder detail: () -> some View, @ViewBuilder mark: () -> some View,
    @ViewBuilder status: () -> some View
  ) -> some View {
    HStack(spacing: 10) {
      name().frame(maxWidth: .infinity, alignment: .leading)
      id().frame(width: 64, alignment: .leading)
      if report.rosterOnly {
        detail().frame(width: 200, alignment: .leading)
      } else {
        if manyHomeworks { detail().frame(width: 120, alignment: .leading) }
        mark().frame(width: 76, alignment: .trailing)
        status().frame(width: 54, alignment: .leading)
      }
    }
    .lineLimit(1)
    .minimumScaleFactor(0.75)
    .frame(height: MarksPDF.rowHeight - 1)
  }
}
