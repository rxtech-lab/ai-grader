import XCTest

@testable import GraderKit

final class AssistantTests: XCTestCase {
  private func report(_ rows: [(name: String, score: String, max: Int)]) throws -> MarksReport {
    let entries = rows.enumerated().map { index, row in
      """
      {"class":{"id":1,"name":"Spring","label":"Spring"},
       "student":{"studentId":"\(index)","name":"\(row.name)","displayId":"0\(index)"},
       "homework":{"id":"hw\(row.max)","rubricId":"hw","title":"Homework \(row.max)","max":\(row.max)},
       "score":\(row.score),"max":\(row.max),"complete":true,"virtual":false}
      """
    }
    let json = "{\"rosterOnly\":false,\"rows\":[\(entries.joined(separator: ","))]}"
    return try JSONDecoder().decode(MarksReport.self, from: Data(json.utf8))
  }

  func testMarksSummaryIgnoresUngradedRows() throws {
    let marks = try report([("Ada", "30", 30), ("Bo", "15", 30), ("Cy", "null", 30)])
    let summary = try XCTUnwrap(marks.summary)
    XCTAssertEqual(summary.scored, 2)
    XCTAssertEqual(summary.fullMarks, 1)
    XCTAssertEqual(summary.average, 22.5.markText)
    XCTAssertEqual(summary.lowest, "15")
    XCTAssertTrue(summary.varies)
    XCTAssertEqual(try report([("Ada", "30", 30), ("Bo", "30", 30)]).summary?.varies, false)
    XCTAssertEqual(marks.rows[2].status, "Ungraded")
    XCTAssertLessThan(marks.rows[2].rank, 0)
    XCTAssertEqual(marks.matching(" ada ").map(\.name), ["Ada"])
  }

  func testMarksSummaryUsesPercentagesAcrossMaximums() throws {
    let marks = try report([("Ada", "30", 30), ("Bo", "5", 10)])
    XCTAssertEqual(marks.summary?.average, 0.75.formatted(.percent))
    XCTAssertEqual(marks.subtitle(), "2 students · 2 homework assignments")
    XCTAssertEqual(marks.subtitle(withCourse: true), "2 students · 2 homework assignments · Spring")
    XCTAssertNil(try report([("Ada", "null", 30)]).summary)
  }

  func testMarkdownBlocks() {
    let blocks = MarkdownBlock.parse(
      """
      ## Result
      Found **two** students.

      - First
      - Second
        1. Nested

      ```csv
      ID,Name
      1,Ada
      ```

      | Name | Score |
      | --- | --- |
      | Ada | 30 |
      | Bo | |
      """)
    XCTAssertEqual(
      blocks.prefix(6).map(\.kind),
      [
        .heading(2), .paragraph, .item(marker: "•", depth: 0), .item(marker: "•", depth: 0),
        .item(marker: "1.", depth: 1), .code
      ])
    XCTAssertEqual(String(blocks[1].text.characters), "Found two students.")
    XCTAssertEqual(String(blocks[5].text.characters), "ID,Name\n1,Ada")
    guard case .table(let rows) = blocks.last?.kind else { return XCTFail("missing table") }
    XCTAssertEqual(rows.map { $0.map { String($0.characters) } }.prefix(2), [["Name", "Score"], ["Ada", "30"]])
    XCTAssertEqual(rows.count, 3)
  }

  func testMarkdownKeepsUnfinishedCodeWhileStreaming() {
    let blocks = MarkdownBlock.parse("Here:\n\n```\na,b\nc")
    XCTAssertEqual(blocks.map(\.kind), [.paragraph, .code])
    XCTAssertEqual(String(blocks[1].text.characters), "a,b\nc")
  }
}
