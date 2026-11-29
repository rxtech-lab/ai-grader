import CoreGraphics
import XCTest

@testable import GraderKit

final class ReviewTests: XCTestCase {
  @MainActor func testUpdateWaitsForActiveGradingBeforeStagingRelaunch() async throws {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    try FileManager.default.createDirectory(at:dir,withIntermediateDirectories:true)
    defer {try? FileManager.default.removeItem(at:dir)}
    let launch=UpdateLaunch(bundle:dir.appendingPathComponent("App.app"),temporaryDirectory:dir)
    let options=ServiceLaunchOptions(arguments:["--data-dir",dir.path])
    var attempts=0
    try await launch.prepare(options,for:"42",interval:.milliseconds(1)){
      attempts+=1
      XCTAssertFalse(FileManager.default.fileExists(atPath:launch.file.path))
      return attempts==3
    }
    XCTAssertEqual(attempts,3)
    XCTAssertEqual(try launch.consume(for:"42",arguments:[]),options)
  }
  func testCroppedQuarterTurnsMatchExport() throws {
    struct Fixture: Decodable {
      struct Page: Decodable {
        let rotation: Int
        let rect: [CGFloat]
      }
      let crop: [CGFloat], bounds: Bounds, pages: [Page]
    }
    let root = (0..<4).reduce(URL(fileURLWithPath: #filePath)) { url, _ in
      url.deletingLastPathComponent()
    }
    let fixture = try JSONDecoder().decode(
      Fixture.self,
      from: Data(
        contentsOf: root.appendingPathComponent("internal/input/testdata/review-rotations.json")))
    let c = fixture.crop
    let crop = CGRect(x: c[0], y: c[1], width: c[2], height: c[3])
    for page in fixture.pages {
      let r = fixture.bounds.pdfRect(crop: crop, rotation: page.rotation)
      XCTAssertEqual([r.minX, r.minY, r.maxX, r.maxY], page.rect)
    }
  }
  func testMixedNewlinesAndEmoji() {
    let passage = Passage("🙂\r\nanswer\ranswer\nanswer\r\nend")
    XCTAssertEqual(passage.display, "🙂\nanswer\nanswer\nanswer\nend")
    let native = (passage.display as NSString).range(of: "answer\nend")
    let original = passage.original(native)
    XCTAssertEqual(original?.0, "answer\r\nend")
    XCTAssertEqual(original?.1, 18)
    XCTAssertEqual(passage.highlight(quote: "answer\r\nend", at: 18), native)
    XCTAssertNil(passage.highlight(quote: "different", at: 18))
  }
  func testOriginsAndTickets() throws {
    let origin = try LaunchProtocol.origin(
      "GRADER_DESKTOP correct http://localhost:3214", token: "correct")
    for bad in [
      "http://localhost:3214?extra", "http://localhost:3214@elsewhere",
      "http://localhost:3214/path", "http://127.0.0.1:3214",
    ] {
      XCTAssertThrowsError(
        try LaunchProtocol.origin("GRADER_DESKTOP correct " + bad, token: "correct"))
    }
    XCTAssertThrowsError(
      try LaunchProtocol.origin("GRADER_DESKTOP incorrect http://localhost:3214", token: "correct"))
    XCTAssertNoThrow(
      try LaunchProtocol.handoff(
        "http://localhost:3214/passkey#abcdefghijklmnopqrst", origin: origin))
    XCTAssertThrowsError(
      try LaunchProtocol.handoff(
        "http://localhost:3215/passkey#abcdefghijklmnopqrst", origin: origin))
  }
  func testFilteredAdvanceAndGeneration() {
    let hw = Homework(
      id: "proof", title: "Proof", description: "", name: "Proof", totalPoints: 10,
      groupWork: false, classId: 1, questions: [])
    let rows = ["A", "B", "C"].enumerated().map {
      Row(id: $1, name: $1, displayId: $1, kind: "student", record: $0, submission: $0, queue: $0)
    }
    func snapshot(_ a: Bool, _ gen: Int) -> Snapshot {
      let records = [a, true, false].map {
        Record(complete: $0, grades: [], feedback: "", memberEvidence: nil, groupFile: nil)
      }
      return Snapshot(
        generation: gen, queued: 0, running: 0, homework: hw, rows: rows, records: records,
        files: [], jobs: nil, source: "", reference: "", notice: "",prepared:true)
    }
    var review = Review()
    review.filter = .todo
    review.apply(snapshot(false, 1))
    review.jobs[0] = Job(
      index: 0, status: "grading", error: nil,
      grades: [Grade(index: 0, score: 8, feedback: "Live", annotations: nil)], log: nil,
      drawings: nil)
    XCTAssertEqual(review.grades(rows[0]).first?.score, 8)
    review.apply(snapshot(true, 1))
    XCTAssertEqual(review.visible.map(\.id), ["A", "C"])
    review.selected = review.neighbor(1)
    XCTAssertEqual(review.current?.id, "C")
    XCTAssertEqual(review.visible.map(\.id), ["C"])
    review.apply(snapshot(true, 2))
    XCTAssertTrue(review.jobs.isEmpty)
  }
  func testJournalSurvivesRestart() throws {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    defer { try? FileManager.default.removeItem(at: dir) }
    let edit = MarkEdit(
      key: EditKey(book: "one", route: "route", row: "A", criterion: 0), position: -1,
      expected: nil, mark: Mark(file: "answer.pdf", page: 1), adjust: true)
    let pending = PendingMark(route: "route", edit: edit)
    try Journal(support: dir).persist(pending)
    let restarted = Journal(support: dir)
    XCTAssertEqual(try restarted.pending(book: "one").map(\.id), [edit.operationId])
    XCTAssertTrue(try restarted.pending(book: "two").isEmpty)
    try restarted.finish(pending)
    XCTAssertTrue(try restarted.pending(book: "one").isEmpty)
  }
}
