import Foundation

package struct GradingCompletionEvent: Decodable, Equatable, Sendable {
  package let id: UInt64
  package let classId: Int
  package let classLabel: String?
  package let homeworkId: String
  package let homeworkName: String
  package let groupWork: Bool?
  package let graded: Int
  package let identified: Int?
  package let failed: Int
  package let needsInput: Int?
  package let canceled: Int?
  package let title: String
  package let body: String

  package var target: GradingNotificationTarget {
    GradingNotificationTarget(classId: classId, homeworkId: homeworkId)
  }
}

package struct GradingNotificationTarget: Equatable, Sendable {
  package let classId: Int
  package let homeworkId: String

  package var route: String {
    "/api/classes/\(classId)/homeworks/" + segment(homeworkId)
  }

  package init(classId: Int, homeworkId: String) {
    self.classId = classId
    self.homeworkId = homeworkId
  }

  package init?(userInfo: [AnyHashable: Any]) {
    let parsedClassID: Int?
    if let value = userInfo["classId"] as? Int {
      parsedClassID = value
    } else if let number = userInfo["classId"] as? NSNumber {
      parsedClassID = number.intValue
    } else {
      parsedClassID = nil
    }
    guard let classId = parsedClassID, classId >= 0,
      let homeworkId = userInfo["homeworkId"] as? String, !homeworkId.isEmpty
    else { return nil }
    self.classId = classId
    self.homeworkId = homeworkId
  }

  package var userInfo: [String: Any] {
    ["classId": classId, "homeworkId": homeworkId]
  }
}
