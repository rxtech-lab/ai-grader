import CoreGraphics
import XCTest

@testable import GraderKit

private struct RotationFixture: Decodable {
  struct Page: Decodable {
    let rotation: Int
    let rect: [CGFloat]
  }

  let crop: [CGFloat], bounds: Bounds, pages: [Page]
}

final class ReviewTests: XCTestCase {
  @MainActor func testUpdateWaitsForActiveGradingBeforeStagingRelaunch() async throws {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer {try? FileManager.default.removeItem(at: dir)}
    let launch=UpdateLaunch(bundle: dir.appendingPathComponent("App.app"), temporaryDirectory: dir)
    let options=ServiceLaunchOptions(arguments: ["--data-dir", dir.path])
    var attempts=0
    try await launch.prepare(options, for: "42", interval: .milliseconds(1)) {
      attempts+=1
      XCTAssertFalse(FileManager.default.fileExists(atPath: launch.file.path))
      return attempts==3
    }
    XCTAssertEqual(attempts, 3)
    XCTAssertEqual(try launch.consume(for: "42", arguments: []), options)
  }
  func testCroppedQuarterTurnsMatchExport() throws {
    let root = (0..<4).reduce(URL(fileURLWithPath: #filePath)) { url, _ in
      url.deletingLastPathComponent()
    }
    let fixture = try JSONDecoder().decode(
      RotationFixture.self,
      from: Data(
        contentsOf: root.appendingPathComponent("internal/input/testdata/review-rotations.json")))
    let box = fixture.crop
    let crop = CGRect(x: box[0], y: box[1], width: box[2], height: box[3])
    for page in fixture.pages {
      let rect = fixture.bounds.pdfRect(crop: crop, rotation: page.rotation)
      XCTAssertEqual([rect.minX, rect.minY, rect.maxX, rect.maxY], page.rect)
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
      "http://localhost:3214/path", "http://127.0.0.1:3214"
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
    let homework = Homework(
      id: "proof", title: "Proof", description: "", name: "Proof", totalPoints: 10,
      groupWork: false, classId: 1, questions: [])
    let rows = ["A", "B", "C"].enumerated().map {
      Row(id: $1, name: $1, displayId: $1, kind: "student", record: $0, submission: $0, queue: $0)
    }
    func snapshot(_ complete: Bool, _ gen: Int) -> Snapshot {
      let records = [complete, true, false].map {
        Record(complete: $0, grades: [], feedback: "", memberEvidence: nil, groupFile: nil)
      }
      return Snapshot(
        generation: gen, queued: 0, running: 0, homework: homework, rows: rows, records: records,
        files: [], jobs: nil, source: "", reference: "", notice: "", prepared: true)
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

  func testInspectorGradeLookupUsesLiveOverridesOnlyForTheGroupRow() {
    func grade(_ index: Int, _ score: Double) -> Grade {
      Grade(index: index, score: score, feedback: "", annotations: nil)
    }
    let homework = Homework(id: "lab", title: "Lab", description: "", name: "Lab",
                            totalPoints: 10, groupWork: true, classId: 1, questions: [])
    let group = Row(id: "group", name: "Team", displayId: "", kind: "group", record: -1, submission: 0, queue: 0)
    let student = Row(id: "001", name: "Sam", displayId: "001", kind: "student", record: 0, submission: 0, queue: 0)
    let record = Record(complete: false, grades: [grade(3, 2), grade(0, 4)], feedback: "",
                        memberEvidence: nil, groupFile: nil)
    let job = Job(index: 0, status: "grading", error: nil, grades: [grade(3, 5), grade(1, 3)],
                  log: nil, drawings: nil)
    var review = Review()
    review.apply(Snapshot(generation: 1, queued: 0, running: 1, homework: homework, rows: [group, student],
                          records: [record], files: [], jobs: [job], source: "", reference: "",
                          notice: "", prepared: true))
    XCTAssertEqual(review.gradesByIndex(group).mapValues(\.score), [1: 3, 3: 5])
    XCTAssertEqual(review.gradesByIndex(student).mapValues(\.score), [0: 4, 3: 2])
    XCTAssertEqual(review.grades(student).map(\.index), [0, 3])
  }

  func testAdjustmentScalesWithHomeworkAndPreservesRawPoints() {
    let homework = Homework(
      id: "lab", title: "Lab", description: "", name: "Lab", totalPoints: 100,
      groupWork: false, classId: 1, questions: [Question(title: "A", description: "", totalPoints: 10)])
    let scores = ReviewScores([0: 8], homework: homework, displayTotal: 10, adjustment: -2.5)
    XCTAssertEqual(scores.earned, 8)
    XCTAssertEqual(scores.final, 7.75)
    XCTAssertEqual(ReviewScores([0: 10], homework: homework, displayTotal: nil, adjustment: 2).final, 102)
    XCTAssertEqual(ReviewScores([0: 1], homework: homework, displayTotal: nil, adjustment: -11).final, 0)
  }

  func testDraftUpdatesOverallScoreOnTheHomeworkDisplayScale() {
    let questions = [6.0, 4.0].map { Question(title: "Question", description: "", totalPoints: $0) }
    let homework = Homework(id: "lab", title: "Lab", description: "", name: "Lab",
                            totalPoints: 10, groupWork: false, classId: 1, questions: questions)
    let ada = Row(id: "A", name: "Ada", displayId: "A", kind: "student", record: 0, submission: 0, queue: 0)
    let other = Row(id: "B", name: "Bo", displayId: "B", kind: "student", record: 1, submission: 1, queue: 1)
    let first = EditKey(book: "book", route: homework.route, row: ada.id, criterion: 0)
    let second = EditKey(book: "book", route: homework.route, row: ada.id, criterion: 1)
    let otherBook = EditKey(book: "other", route: homework.route, row: ada.id, criterion: 0)
    let review = Review()
    let saved = [
      0: Grade(index: 0, score: 4.5, feedback: "", annotations: nil),
      1: Grade(index: 1, score: 4, feedback: "", annotations: nil)
    ]
    let drafts = [first: Draft(2.5.formatted()), second: Draft("5"), otherBook: Draft("0")]
    let adaScores = review.displayedScores(ada, grades: saved, homework: homework, book: "book", drafts: drafts)
    let boScores = review.displayedScores(other, grades: saved, homework: homework, book: "book", drafts: drafts)
    let scaledAda = ReviewScores(adaScores, homework: homework, displayTotal: 5)
    let scaledBo = ReviewScores(boScores, homework: homework, displayTotal: 5)
    XCTAssertEqual(adaScores, [0: 2.5, 1: 4])
    XCTAssertEqual(scaledAda.earned, 6.5)
    XCTAssertEqual(scaledAda.final, 3.25)
    XCTAssertEqual(scaledBo.final, 4.25)
    XCTAssertEqual(ReviewScores(adaScores, homework: homework, displayTotal: nil).final, 6.5)
  }
}
