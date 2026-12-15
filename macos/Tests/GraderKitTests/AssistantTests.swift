import XCTest

@testable import GraderKit

final class AssistantTests: XCTestCase {
  @MainActor
  func testLocalFilesAreSnapshotsAndOnlyNamesAreSaved() async throws {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let file = dir.appendingPathComponent("team.csv")
    let data = Data("group,id\n7,0042".utf8)
    try data.write(to: file)
    let chat = AssistantSession()
    try chat.restore(book: "test", support: dir)
    chat.attachments = try await ChatAttachment.adding([file], to: [])
    try Data("changed".utf8).write(to: file)
    XCTAssertEqual(chat.attachments.first?.payload, ["name": "team.csv", "data": data.base64EncodedString()])
    var entry = ChatEntry(role: "user", text: "Update group 7")
    entry.fileNames = chat.attachments.map(\.name)
    chat.messages = [entry]
    try chat.save()
    let restored = AssistantSession()
    try restored.restore(book: "test", support: dir)
    XCTAssertEqual(restored.messages.first?.fileNames, ["team.csv"])
    XCTAssertTrue(restored.attachments.isEmpty)
    try chat.newChat()
    XCTAssertTrue(chat.attachments.isEmpty)
  }

  private struct ReportRow {
    let name: String
    let score: String
    let max: Int
  }

  private func report(_ rows: [ReportRow]) throws -> MarksReport {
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

  func testWorkbookSheetsDecodeCellsAndKeepOlderReports() throws {
    let json = #"""
      {"report":{"rosterOnly":false,"rows":[],"sheets":[
        {"name":"Grid","rosterOnly":false,"custom":true,"columns":["Student","Year","HW1"],
         "cells":[["Ada",2027,8.5],["Bo",2027,""]],"rows":[],"csv":"QQ=="},
        {"name":"Roster","rosterOnly":true,"custom":false,"columns":["Student"],"cells":[["Ada"]],"rows":[]}]},
       "files":{"xlsx":"QQ=="}}
      """#
    let table = try MarksTable(title: "Book", plan: [:], data: Data(json.utf8))
    XCTAssertTrue(table.report.isCustom)
    XCTAssertEqual(table.sheets.map(\.name), ["Grid", "Roster"])
    let grid = try XCTUnwrap(table.sheets.first)
    XCTAssertEqual(grid.cells[0].map(\.text), ["Ada", "2027", 8.5.markText])
    XCTAssertTrue(grid.cells[0][2].isNumber)
    XCTAssertEqual(grid.matching("bo"), [1])
    XCTAssertEqual(grid.csv, Data("A".utf8))
    XCTAssertNil(table.sheets[1].csv)
    let older = try report([.init(name: "Ada", score: "1", max: 2)])
    XCTAssertNil(older.sheets)
    XCTAssertFalse(older.isCustom)
  }

  func testMarksSummaryIgnoresUngradedRows() throws {
    let marks = try report([
      .init(name: "Ada", score: "30", max: 30),
      .init(name: "Bo", score: "15", max: 30),
      .init(name: "Cy", score: "null", max: 30)
    ])
    let summary = try XCTUnwrap(marks.summary)
    XCTAssertEqual(summary.scored, 2)
    XCTAssertEqual(summary.fullMarks, 1)
    XCTAssertEqual(summary.average, 22.5.markText)
    XCTAssertEqual(summary.lowest, "15")
    XCTAssertTrue(summary.varies)
    let tied = try report([.init(name: "Ada", score: "30", max: 30), .init(name: "Bo", score: "30", max: 30)])
    XCTAssertEqual(tied.summary?.varies, false)
    XCTAssertEqual(marks.rows[2].status, "Ungraded")
    XCTAssertLessThan(marks.rows[2].rank, 0)
    XCTAssertEqual(marks.matching(" ada ").map(\.name), ["Ada"])
  }

  func testMarksSummaryUsesPercentagesAcrossMaximums() throws {
    let marks = try report([.init(name: "Ada", score: "30", max: 30), .init(name: "Bo", score: "5", max: 10)])
    XCTAssertEqual(marks.summary?.average, 0.75.formatted(.percent))
    XCTAssertEqual(marks.subtitle(), "2 students · 2 homework assignments")
    XCTAssertEqual(marks.subtitle(withCourse: true), "2 students · 2 homework assignments · Spring")
    XCTAssertNil(try report([.init(name: "Ada", score: "null", max: 30)]).summary)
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

extension AssistantTests {
  func testOverlappingToolCallsUpdateInPlace() throws {
    var reply = ChatEntry(role: "assistant", text: "")
    func send(_ json: String) throws {
      reply.receive(try JSONDecoder().decode(ChatEvent.self, from: Data(json.utf8)))
    }
    try send(#"{"type":"tool","itemId":"a","text":"Read marks","status":"running"}"#)
    try send(#"{"type":"delta","text":"Found "}"#)
    try send(#"{"type":"tool","itemId":"b","text":"Read marks","status":"running"}"#)
    try send(#"{"type":"tool","itemId":"b","status":"failed"}"#)
    try send(#"{"type":"tool","itemId":"a","status":"succeeded"}"#)
    try send(#"{"type":"tool","itemId":"c","text":"Export","status":"running"}"#)
    try send(#"{"type":"done","text":"Found two."}"#)
    reply.finish()
    XCTAssertEqual(reply.text, "Found two.")
    XCTAssertEqual(reply.tools.map(\.id), ["a", "b", "c"])
    XCTAssertEqual(reply.tools.map(\.status), [.succeeded, .failed, .interrupted])
    XCTAssertEqual(reply.tools.first?.label, "Read marks")
    XCTAssertEqual(reply.transcriptText, "Found two.\nRead marks failed. The reason was not recorded.")
  }

  func testGroupFailureSurvivesReplay() throws {
    var reply = ChatEntry(role: "assistant", text: "")
    for event in [
      #"{"type":"tool","itemId":"a","text":"Using update group","status":"running"}"#,
      #"{"type":"tool","itemId":"a","status":"failed","error":"The uploads list different team members."}"#
    ] {
      reply.receive(try JSONDecoder().decode(ChatEvent.self, from: Data(event.utf8)))
    }
    let saved = try PropertyListEncoder().encode(reply)
    let restored = try PropertyListDecoder().decode(ChatEntry.self, from: saved)
    XCTAssertEqual(restored.tools.first?.error, "The uploads list different team members.")
    XCTAssertEqual(restored.transcriptText, "Update group failed. The uploads list different team members.")
    XCTAssertTrue(restored.text.isEmpty)
  }

  @MainActor
  func testRestoreAndNewChatAreScopedToGradebook() throws {
    let support = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    defer { try? FileManager.default.removeItem(at: support) }
    let session = AssistantSession()
    try session.restore(book: "one", support: support)
    session.agent = "claude"
    session.modelName = "custom"
    let table = try MarksTable(
      title: "Spring", plan: ["classIds": [1]],
      data: Data(#"{"report":{"rows":[],"rosterOnly":true},"files":{"csv":"QQ=="}}"#.utf8))
    var reply = ChatEntry(role: "assistant", text: "Here.", tables: [table])
    reply.receive(ChatEvent(type: "tool", text: "Read marks", itemId: "a", status: "succeeded", error: nil))
    session.messages = [ChatEntry(role: "user", text: "Marks?"), reply]
    try session.save()
    let other = AssistantSession()
    try other.restore(book: "two", support: support)
    XCTAssertTrue(other.messages.isEmpty)
    let reopened = AssistantSession()
    try reopened.restore(book: "one", support: support)
    XCTAssertEqual(reopened.messages.map(\.text), ["Marks?", "Here."])
    XCTAssertEqual(reopened.messages.last?.tools, reply.tools)
    XCTAssertEqual(reopened.messages.last?.tables.first?.files["csv"], Data("A".utf8))
    XCTAssertEqual(reopened.plan?["classIds"] as? [Int], [1])
    XCTAssertEqual(reopened.agent, "claude")
    XCTAssertEqual(reopened.modelName, "custom")
    reopened.draft = "Next"
    reopened.streaming = true
    try reopened.newChat()
    XCTAssertEqual(reopened.messages.count, 2)
    reopened.streaming = false
    try reopened.newChat()
    XCTAssertTrue(reopened.draft.isEmpty)
    XCTAssertNil(reopened.plan)
    let fresh = AssistantSession()
    try fresh.restore(book: "one", support: support)
    XCTAssertTrue(fresh.messages.isEmpty)
  }
}
