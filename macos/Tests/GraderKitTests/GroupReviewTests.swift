import XCTest

@testable import GraderKit

final class GroupReviewTests: XCTestCase {
  private func snapshot(identified: Bool = true) throws -> Snapshot {
    let pending =
      #"{"id":"pending","name":"Team.pdf","displayId":"","record":-1,"submission":0,"queue":0,"kind":"group"}"#
    let ids = identified ? #"["a","b"]"# : #"["pending"]"#
    let members = """
      {"id":"a","name":"Lin","displayId":"01","record":0,"submission":0,"queue":0,"kind":"student"},
      {"id":"b","name":"Sam","displayId":"02","record":1,"submission":0,"queue":0,"kind":"student"}
      """
    let json = """
      {
        "homework":{"id":"lab","name":"Lab","title":"Lab","classId":1,"description":"","groupWork":true,
          "totalPoints":10,"questions":[{"title":"Report","description":"","totalPoints":10}]},
        "generation":1,"queued":0,"running":0,"files":[],"source":"","reference":"","notice":"","prepared":true,
        "rows":[
          {"id":"c","name":"Bo","displayId":"03","record":2,"submission":-1,"queue":-1,"kind":"record"},
          \(identified ? members : pending),
          {"id":"d","name":"Jo","displayId":"04","record":-1,"submission":-1,"queue":-1,"kind":"roster"}
        ],
        "groups":[
          {"id":"g2","name":"Group 2","file":"Old.pdf","queue":-1,"rowIds":["c"]},
          {"id":"g7","name":"Group 7","file":"Team.pdf","queue":0,"rowIds":\(ids)}
        ],
        "records":[
          {"complete":true,"feedback":"","grades":[{"index":0,"score":9,"feedback":""}]},
          {"complete":false,"feedback":"","grades":[]},
          {"complete":true,"feedback":"","grades":[{"index":0,"score":8,"feedback":""}]}
        ]
      }
      """
    return try JSONDecoder().decode(Snapshot.self, from: Data(json.utf8))
  }

  func testLiveQuestionFollowsSubmissionAcrossUpdatesAndCancellation() throws {
    var review = Review()
    review.apply(try snapshot())
    review.selected = "c"
    let json = """
      {"index":0,"status":"grading","issue":"Who contributed?","questionId":11,
       "questionOptions":["Lin","Sam"],"multiSelect":true,
       "log":[{"kind":"status","text":"Waiting for instructor: Who contributed?"}]}
      """
    var job = try JSONDecoder().decode(Job.self, from: Data(json.utf8))
    review.jobs[0] = job
    let question = try XCTUnwrap(review.groupQuestion(for: 0))
    XCTAssertEqual(question.name, "Group 7")
    XCTAssertEqual(question.liveID, 11)
    XCTAssertEqual(question.options, ["Lin", "Sam"])
    XCTAssertTrue(question.multiSelect)
    XCTAssertEqual(review.groupQuestions.map(\.id), [question.id])
    XCTAssertNil(review.groupQuestion(for: -1))
    review.apply(try snapshot())
    XCTAssertEqual(review.groupQuestions.first?.id, question.id)

    job.questionId = 12
    review.jobs[0] = job
    XCTAssertNotEqual(try XCTUnwrap(review.groupQuestion(for: 0)).id, question.id)
    job.issue = nil
    job.questionId = nil
    review.jobs[0] = job
    XCTAssertTrue(review.groupQuestions.isEmpty)

    let canceled = Job(index: 0, status: "canceled", error: nil, grades: nil, log: job.log, drawings: nil)
    review.jobs[0] = canceled
    XCTAssertEqual(canceled.lastInstructorPrompt, question.issue)
    XCTAssertTrue(review.groupQuestions.isEmpty)
  }

  func testGroupRetryRemainsAnswerableWithoutLiveQuestionID() throws {
    var review = Review()
    review.apply(try snapshot(identified: false))
    review.jobs[0] = Job(issue: "Which team?", index: 0, status: "error", error: "Missing team",
      grades: nil, log: nil, drawings: nil, identifyOnly: true, finishedAt: 42)
    let question = try XCTUnwrap(review.groupQuestion(for: 0))
    XCTAssertTrue(question.identifying)
    XCTAssertNil(question.liveID)
  }

  func testSavedReviewRequiresAllMembers() throws {
    var review = Review()
    review.apply(try snapshot())
    let member = try XCTUnwrap(review.session?.rows.first { $0.id == "a" })
    XCTAssertTrue(review.isRegrade(member))
    XCTAssertFalse(review.hasSavedGrades(member))
    let complete = try XCTUnwrap(review.session?.rows.first { $0.id == "c" })
    XCTAssertTrue(review.hasSavedGrades(complete))
  }

  func testIdentificationKeepsCurrentReportAndStudentScoresSeparate() throws {
    var review = Review()
    review.apply(try snapshot(identified: false))
    review.selected = "pending"
    XCTAssertEqual(review.unidentifiedReports.map(\.id), ["pending"])
    XCTAssertTrue(try XCTUnwrap(review.visibleGroups?.groups.last).unresolved)
    review.apply(try snapshot())
    XCTAssertTrue(review.unidentifiedReports.isEmpty)
    XCTAssertEqual(review.current?.id, "a")
    XCTAssertEqual(review.group(containing: review.selected)?.group.name, "Group 7")
    let first = try XCTUnwrap(review.current)
    review.selected = review.neighbor(1)
    let second = try XCTUnwrap(review.current)
    XCTAssertEqual(second.id, "b")
    XCTAssertEqual(second.submission, first.submission)
    let homework = try XCTUnwrap(review.session?.homework)
    let key = EditKey(book: "book", route: homework.route, row: second.id, criterion: 0)
    func scores(_ row: Row) -> [Int: Double] {
      review.displayedScores(
        row, grades: review.gradesByIndex(row), homework: homework, book: "book", drafts: [key: Draft("7")])
    }
    XCTAssertEqual(scores(first), [0: 9])
    XCTAssertEqual(scores(second), [0: 7])
  }

  func testIdentifyAllSkipsBusyReportsAndCanRetryFailures() throws {
    var review = Review()
    review.apply(try snapshot(identified: false))
    for status in ["queued", "grading", "canceling", "error", "canceled"] {
      review.jobs[0] = Job(index: 0, status: status, error: nil, grades: nil, log: nil, drawings: nil)
      XCTAssertEqual(review.unidentifiedReports.map(\.id), ["error", "canceled"].contains(status) ? ["pending"] : [])
    }
  }

  func testIdentificationProgressFollowsJobsAcrossSearchAndRetry() throws {
    var review = Review()
    var session = try snapshot(identified: false)
    session.groups = [
      SubmissionGroup(id: "g2", name: "Group 2", file: "Old.pdf", queue: 1, rowIds: ["c"]),
      try XCTUnwrap(session.groups?.last)
    ]
    review.apply(session)
    review.search = "no matches"
    func job(_ index: Int, _ status: String, identifying: Bool = true) -> Job {
      Job(index: index, status: status, error: nil, grades: nil, log: nil, drawings: nil,
          identifyOnly: identifying)
    }
    review.jobs[0] = job(0, "grading", identifying: false)
    XCTAssertNil(review.identificationProgress)
    XCTAssertNil(review.jobs[0]?.identificationStatus)
    review.jobs[0] = job(0, "queued")
    review.jobs[1] = job(1, "grading")
    XCTAssertEqual(review.identificationProgress?.queued, 1)
    XCTAssertEqual(review.identificationProgress?.active, 1)
    review.jobs[1] = job(1, "error")
    XCTAssertEqual(review.identificationProgress?.failed, 1)
    review.jobs[1] = job(1, "done")
    XCTAssertEqual(review.identificationProgress?.identified, 1)
    XCTAssertEqual(review.identificationProgress?.failed, 0)
    review.jobs[0] = job(0, "canceling")
    XCTAssertEqual(review.identificationProgress?.active, 1)
    review.jobs[0] = job(0, "canceled")
    XCTAssertNil(review.identificationProgress)
  }

  func testIdentificationShowsLatestStatusWithoutExposingOtherLogEntries() {
    let log = [
      LogLine(kind: "status", text: "Starting Codex"),
      LogLine(kind: "status", text: "Reading submission"),
      LogLine(kind: "message", text: "Other activity")
    ]
    let job = Job(index: 0, status: "grading", error: nil, grades: nil, log: log, drawings: nil,
                  identifyOnly: true)
    XCTAssertEqual(job.identificationStatus, "Reading submission")
  }

  func testUnassignedRosterDoesNotPreselectAStudentBeforeImport() throws {
    var review = Review()
    var empty = try snapshot()
    empty.groups = []
    review.apply(empty)
    XCTAssertNil(review.selected)
    XCTAssertFalse(try XCTUnwrap(review.visibleGroups).unassigned.isEmpty)
    review.apply(try snapshot())
    XCTAssertEqual(review.selected, "c")
  }

  func testQueuedGroupIsReadOnlyAndBlankMemberSharesRegradeAction() throws {
    var review = Review()
    review.apply(try snapshot())
    let team = try XCTUnwrap(review.group(containing: "b"))
    let member = try XCTUnwrap(team.rows.last)
    XCTAssertTrue(review.grades(member).isEmpty)
    XCTAssertTrue(review.isRegrade(member))
    XCTAssertTrue(review.canEdit(member))
    review.jobs[0] = Job(index: 0, status: "queued", error: nil, grades: nil, log: nil, drawings: nil)
    XCTAssertFalse(team.rows.contains(where: review.canEdit))
    let homework = try XCTUnwrap(review.session?.homework)
    let zero = ReviewScores([0: 0], homework: homework, displayTotal: nil)
    XCTAssertFalse(zero.byQuestion.isEmpty)
    XCTAssertEqual(zero.final, 0)
  }

  func testSearchAndFiltersKeepWholeGroupsAndSeparateUnassigned() throws {
    var review = Review()
    review.apply(try snapshot())
    XCTAssertEqual(review.visibleGroups?.unassigned.map(\.id), ["d"])
    for query in ["group 7", "team.pdf", "Sam", "01"] {
      review.search = query
      XCTAssertEqual(review.visible.map(\.id), ["a", "b"])
    }
    review.search = ""
    review.filter = .graded
    XCTAssertEqual(review.visible.map(\.id), ["c"])
    review.filter = .todo
    XCTAssertEqual(review.visible.map(\.id), ["a", "b"])
    review.filter = .issues
    XCTAssertTrue(review.visible.isEmpty)
    review.jobs[0] = Job(index: 0, status: "error", error: "No match", grades: nil,
                         log: nil, drawings: nil, identifyOnly: true)
    XCTAssertEqual(review.visible.map(\.id), ["a", "b"])
  }
}
