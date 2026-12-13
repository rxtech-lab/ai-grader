import Foundation
import GraderKit
import XCTest

final class GradingNotificationTests: XCTestCase {
  func testDecodesCompletionEventAndBuildsRoute() throws {
    let raw = """
      {
        "id": 7,
        "classId": 3,
        "classLabel": "CS 101 · Fall 2027",
        "homeworkId": "hw 1/a",
        "homeworkName": "Homework 1",
        "groupWork": false,
        "graded": 5,
        "failed": 1,
        "title": "Grading complete",
        "body": "Homework 1 · 5 graded, 1 failed"
      }
      """
    let event = try JSONDecoder().decode(GradingCompletionEvent.self, from: Data(raw.utf8))
    XCTAssertEqual(event.id, 7)
    XCTAssertEqual(event.classId, 3)
    XCTAssertEqual(event.classLabel, "CS 101 · Fall 2027")
    XCTAssertEqual(event.homeworkId, "hw 1/a")
    XCTAssertEqual(event.graded, 5)
    XCTAssertEqual(event.failed, 1)
    XCTAssertEqual(event.title, "Grading complete")
    XCTAssertEqual(event.body, "Homework 1 · 5 graded, 1 failed")
    XCTAssertEqual(event.target.route, "/api/classes/3/homeworks/hw%201%2Fa")
  }

  func testNotificationTargetRoundTripsUserInfo() {
    let original = GradingNotificationTarget(classId: 4, homeworkId: "lab-2")
    let decoded = GradingNotificationTarget(userInfo: original.userInfo)
    XCTAssertEqual(decoded, original)
    XCTAssertNil(GradingNotificationTarget(userInfo: ["classId": 4, "homeworkId": ""]))
    XCTAssertNil(GradingNotificationTarget(userInfo: ["classId": -1, "homeworkId": "lab-2"]))
    XCTAssertNil(GradingNotificationTarget(userInfo: [:]))
  }
}
