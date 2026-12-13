import Foundation

package struct GradingReviewer: Identifiable {
  package let id = UUID()
  package var agent: String
  package var model: String
  package var instructions: String

  package init(agent: String = "codex", model: String = "", instructions: String = "") {
    self.agent = agent.isEmpty ? "codex" : agent
    self.model = model
    self.instructions = instructions
  }
}

package struct ReviewPanel {
  package var enabled: Bool
  package private(set) var members: [GradingReviewer]

  package init(settings: [String: Any] = [:], required: Bool = false, useLastReviewers: Bool = false) {
    let previous = useLastReviewers ? settings["lastGradingReviewers"] as? [String: Any] : nil
    let team = previous ?? settings["gradingTeam"] as? [String: Any] ?? [:]
    enabled = required || team["enabled"] as? Bool == true
    if let list = team["reviewers"] as? [[String: String]], !list.isEmpty {
      members = list.map {
        GradingReviewer(agent: $0["agent"] ?? "", model: $0["model"] ?? "", instructions: $0["instructions"] ?? "")
      }
    } else {
      members = [GradingReviewer(agent: team["reviewer"] as? String ?? "",
        model: team["reviewerModel"] as? String ?? "", instructions: team["reviewerInstructions"] as? String ?? "")]
    }
  }

  package mutating func save(_ member: GradingReviewer) {
    if let index = members.firstIndex(where: { $0.id == member.id }) {
      members[index] = member
    } else {
      members.append(member)
    }
  }

  package mutating func remove(_ member: GradingReviewer) {
    guard members.count > 1 else { return }
    members.removeAll { $0.id == member.id }
  }

  package var payload: [String: Any] {
    ["enabled": enabled, "reviewers": members.map {
      ["agent": $0.agent, "model": $0.model, "instructions": $0.instructions]
    }]
  }
}
