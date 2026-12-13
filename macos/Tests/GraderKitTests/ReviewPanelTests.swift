import XCTest
@testable import GraderKit

final class ReviewPanelTests: XCTestCase {
  func testGradingRestoresLastPanelIncludingDisabledState() {
    let defaults: [String: Any] = ["enabled": true, "reviewer": "codex", "reviewerModel": "default"]
    var settings: [String: Any] = ["gradingTeam": defaults]
    XCTAssertEqual(ReviewPanel(settings: settings, useLastReviewers: true).members.first?.model, "default")

    settings["lastGradingReviewers"] = [
      "enabled": false,
      "reviewers": [
        ["agent": "codex", "model": "first", "instructions": "check math"],
        ["agent": "acp:sample", "model": "second", "instructions": "verify citations"]
      ]
    ]
    let panel = ReviewPanel(settings: settings, useLastReviewers: true)
    XCTAssertFalse(panel.enabled)
    XCTAssertEqual(panel.members.map(\.agent), ["codex", "acp:sample"])
    XCTAssertEqual(panel.members.map(\.model), ["first", "second"])
    XCTAssertEqual(panel.members.map(\.instructions), ["check math", "verify citations"])
    XCTAssertTrue(ReviewPanel(settings: settings, required: true, useLastReviewers: true).enabled)
    XCTAssertEqual(ReviewPanel(settings: settings).members.first?.model, "default")
  }

  func testLegacyReviewerAndPanelRoundTrip() throws {
    let legacy = ["reviewer": "acp:sample", "reviewerModel": "first", "reviewerInstructions": "check math"]
    var panel = ReviewPanel(settings: ["gradingTeam": legacy], required: true)
    XCTAssertTrue(panel.enabled)
    XCTAssertEqual(panel.members.first?.agent, "acp:sample")
    panel.save(GradingReviewer(agent: "acp:sample", model: "second", instructions: "verify citations"))
    var edited = panel.members[0]
    edited.instructions = "check all calculations"
    panel.save(edited)
    let data = try JSONSerialization.data(withJSONObject: ["gradingTeam": panel.payload])
    let settings = try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any])
    var restored = ReviewPanel(settings: settings)
    XCTAssertTrue(restored.enabled)
    XCTAssertEqual(restored.members.map(\.model), ["first", "second"])
    XCTAssertEqual(restored.members.map(\.instructions), ["check all calculations", "verify citations"])
    restored.remove(restored.members[0])
    restored.remove(restored.members[0])
    XCTAssertEqual(restored.members.map(\.model), ["second"])
  }
}
