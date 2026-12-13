import GraderKit
import SwiftUI

/// Live agent activity for one hand-in, drawn as a timeline. Steps show a
/// spinner while they run and a checkmark once they finish. Follows new
/// output unless the user turns following off.
struct ActivityLog: View {
  let job: Job?
  var question: GroupQuestion?
  var answerQuestion: (GroupQuestion) -> Void = { _ in }
  @State private var closedQuestion: ActivityItem?
  @State private var follow = true
  @State private var failedTool: ActivityItem?
  var body: some View {
    if let job, job.status != "idle" {
      let items = ActivityItem.build(job.log ?? [], job: job, question: question)
      let answer = question.map { pending in { answerQuestion(pending) } }
      let working = job.active && question == nil && items.last?.isRunning != true
      VStack(spacing: 0) {
        ActivityHeader(job: job, steps: items.reduce(0) { $0 + $1.stepCount }, follow: $follow, answer: answer)
        Divider()
        ScrollViewReader { proxy in
          ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
              ForEach(Array(items.enumerated()), id: \.element.id) { offset, item in
                ActivityRow(
                  item: item, first: offset == 0, last: offset == items.count - 1 && !working,
                  showError: { failedTool = item },
                  showQuestion: {
                    if let answer { answer() } else { closedQuestion = item }
                  })
              }
              if working {
                ActivityRow(
                  item: ActivityItem(id: -1, kind: .step(.running, count: 1), text: "Working…"),
                  first: items.isEmpty, last: true)
              }
              Color.clear.frame(height: 1).id("end")
            }
            .padding(.horizontal, 14).padding(.vertical, 10)
            .traceInspectorScroll(.activity, items: items.count)
          }
          .onAppear { if follow { proxy.scrollTo("end", anchor: .bottom) } }
          .onChange(of: job.log?.count ?? 0) { _, _ in
            if follow { proxy.scrollTo("end", anchor: .bottom) }
          }
          .onChange(of: follow) { _, enabled in
            if enabled { withAnimation { proxy.scrollTo("end", anchor: .bottom) } }
          }
        }
      }
      .sheet(item: $closedQuestion) { item in
        NavigationStack {
          Form {
            Section {
              Text(item.text).textSelection(.enabled)
            } header: {
              Text("Instructor clarification")
            } footer: {
              Text("Grading was canceled before an answer was received. Start grading again to continue.")
            }
          }
          .formStyle(.grouped)
          .navigationTitle("Question Closed")
          .toolbar {
            ToolbarItem(placement: .confirmationAction) {
              Button("Done") { closedQuestion = nil }.keyboardShortcut(.defaultAction)
            }
          }
        }
        .sheetFrame(width: 520, height: 360)
      }
      .sheet(item: $failedTool) { ToolErrorSheet(title: $0.text, errors: $0.toolErrors) }
    } else {
      ContentUnavailableView(
        "No Activity", systemImage: "waveform.path.ecg",
        description: Text("No grading activity for this hand-in yet."))
    }
  }
}

private struct ActivityHeader: View {
  let job: Job
  let steps: Int
  @Binding var follow: Bool
  let answer: (() -> Void)?
  private struct Badge {
    let label: String, symbol: String?, tint: Color
  }
  private var state: Badge {
    if answer != nil {
      return Badge(label: "Needs answer", symbol: "questionmark.bubble.fill", tint: .orange)
    }
    switch job.status {
    case "grading":
      return Badge(label: job.reviewing == true ? "Reviewing" : "Grading", symbol: nil, tint: .accentColor)
    case "canceling": return Badge(label: "Canceling", symbol: nil, tint: .orange)
    case "queued": return Badge(label: "Queued", symbol: "clock", tint: .secondary)
    case "done": return Badge(label: "Done", symbol: "checkmark.circle.fill", tint: .green)
    case "error": return Badge(label: "Failed", symbol: "xmark.octagon.fill", tint: .red)
    case "canceled": return Badge(label: "Canceled", symbol: "stop.circle.fill", tint: .secondary)
    default: return Badge(label: job.status.capitalized, symbol: "circle", tint: .secondary)
    }
  }
  private var badge: some View {
    HStack(spacing: 5) {
      if let symbol = state.symbol {
        Image(systemName: symbol)
      } else {
        ProgressView().controlSize(.mini)
      }
      Text(state.label)
    }
    .font(.caption.weight(.semibold))
    .padding(.horizontal, 8).padding(.vertical, 3)
    .background(state.tint.opacity(0.15), in: Capsule())
    .foregroundStyle(state.tint)
  }

  var body: some View {
    HStack(spacing: 8) {
      if let answer {
        Button(action: answer) { badge }
          .buttonStyle(.plain)
          .help("Answer instructor question")
          .accessibilityIdentifier("activity-answer-badge")
      } else {
        badge
      }
      if let started = job.startedAt {
        TimelineView(.periodic(from: .now, by: 1)) { context in
          let end = job.finishedAt ?? context.date.timeIntervalSince1970 * 1000
          let seconds = max(0, Int((end - started) / 1000))
          Label(String(format: "%d:%02d", seconds / 60, seconds % 60), systemImage: "timer")
            .labelStyle(.titleAndIcon)
            .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
        }
      }
      if steps > 0 {
        Text("\(steps) step\(steps == 1 ? "" : "s")")
          .font(.caption).foregroundStyle(.tertiary)
      }
      Spacer()
      Toggle(isOn: $follow) { Image(systemName: "arrow.down.to.line") }
        .toggleStyle(.button).controlSize(.small)
        .help(follow ? "Following new activity" : "Follow new activity")
    }
    .padding(.horizontal, 14).padding(.vertical, 8)
  }
}

private enum StepState {
  case running, done, failed, canceled

  /// The state shown for several identical steps folded into one row.
  func merged(_ other: StepState) -> StepState {
    for state in [StepState.running, .failed, .canceled] where self == state || other == state {
      return state
    }
    return .done
  }
}

/// One row of the activity timeline. Consecutive identical steps fold into a
/// single row with a repeat count.
private struct ActivityItem: Identifiable {
  enum Kind {
    case step(StepState, count: Int)
    case instructor(closed: Bool)
    case question(number: String?)
    case entry(String)
  }
  let id: Int
  var kind: Kind
  let text: String
  /// One entry per failed call, including calls that reported no error text.
  var toolErrors: [String?] = []

  var isRunning: Bool {
    if case .step(.running, _) = kind { return true }
    return false
  }
  var stepCount: Int {
    if case .instructor = kind { return 1 }
    if case .step(_, let count) = kind { return count }
    return 0
  }

  static func build(_ log: [LogLine], job: Job, question: GroupQuestion?) -> [ActivityItem] {
    var items: [ActivityItem] = []
    for (index, line) in log.enumerated() {
      switch line.kind {
      case "status", "tool":
        let state = stepState(line, isLast: index == log.count - 1, job: job)
        let failedTool = line.kind == "tool" && state == .failed
        if let previous = items.last, previous.text == line.text,
          case .step(let earlier, let count) = previous.kind {
          items[items.count - 1].kind = .step(earlier.merged(state), count: count + 1)
          if failedTool { items[items.count - 1].toolErrors.append(line.toolError) }
        } else {
          items.append(ActivityItem(
            id: index, kind: .step(state, count: 1), text: line.text,
            toolErrors: failedTool ? [line.toolError] : []))
        }
      case "question":
        if let match = line.text.wholeMatch(of: #/Assessing Q(\d+) · (.+)/#) {
          items.append(
            ActivityItem(id: index, kind: .question(number: String(match.1)), text: String(match.2)))
        } else {
          items.append(ActivityItem(id: index, kind: .question(number: nil), text: line.text))
        }
      default:
        items.append(ActivityItem(id: index, kind: .entry(line.kind), text: line.text))
      }
    }
    // Only the structured pending question can accept an answer. A canceled
    // attempt retains the last prompt in its log for read-only inspection.
    if let question {
      if job.lastInstructorPrompt == question.issue { items.removeLast() }
      items.append(ActivityItem(id: log.count, kind: .instructor(closed: false), text: question.issue))
    } else if job.status == "canceled", let issue = job.lastInstructorPrompt {
      items.removeLast()
      items.append(ActivityItem(id: log.count, kind: .instructor(closed: true), text: issue))
    }
    return items
  }

  /// Tool calls report their own result. Progress lines don't, so the newest
  /// one is what the agent is doing now and earlier ones are finished.
  private static func stepState(_ line: LogLine, isLast: Bool, job: Job) -> StepState {
    switch line.status {
    case "succeeded": return .done
    case "failed": return .failed
    case "canceled": return .canceled
    case "running": return job.active ? .running : .canceled
    default:
      guard isLast else { return .done }
      switch job.status {
      case "grading", "canceling": return .running
      case "error": return .failed
      case "canceled": return .canceled
      default: return .done
      }
    }
  }
}

private struct ActivityRow: View {
  let item: ActivityItem
  let first: Bool
  let last: Bool
  var showError: () -> Void = {}
  var showQuestion: () -> Void = {}

  private static let pad: CGFloat = 5
  private static let icon: CGFloat = 18
  private static let gap: CGFloat = 3

  var body: some View {
    InspectorScrollSample.active?.activityBodies += 1
    return Group {
      if case .instructor(let closed) = item.kind {
        Button(action: showQuestion) { row.contentShape(Rectangle()) }
          .buttonStyle(.plain)
          .help(closed ? "View closed question" : "Answer instructor question")
          .accessibilityIdentifier("activity-instructor-question")
      } else if item.toolErrors.isEmpty {
        row
      } else {
        Button(action: showError) {
          row.contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Show tool error details")
        .accessibilityHint("Opens the error details for this tool")
      }
    }
    .background(alignment: .topLeading) { rail }
  }

  private var row: some View {
    HStack(alignment: .top, spacing: 10) {
      indicator
        .frame(width: Self.icon, height: Self.icon)
      content
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 1)
    }
    .padding(.vertical, Self.pad)
    .padding(.top, isQuestion && !first ? 8 : 0)
  }

  private var isQuestion: Bool {
    if case .question = item.kind { return true }
    return false
  }

  /// The vertical line linking rows, broken around each row's indicator.
  private var rail: some View {
    let top = (isQuestion && !first ? 8 : 0) + Self.pad - Self.gap
    return VStack(spacing: 0) {
      Rectangle().opacity(first ? 0 : 1).frame(height: max(0, top))
      Color.clear.frame(height: Self.icon + Self.gap * 2)
      Rectangle().opacity(last ? 0 : 1)
    }
    .frame(width: 1)
    .foregroundStyle(.separator)
    .padding(.leading, Self.icon / 2 - 0.5)
  }

  @ViewBuilder private var indicator: some View {
    switch item.kind {
    case .step(let state, _):
      switch state {
      case .running: ProgressView().controlSize(.small).scaleEffect(0.75)
      case .done: symbol("checkmark.circle.fill", .green)
      case .failed: symbol("xmark.circle.fill", .red)
      case .canceled: symbol("minus.circle.fill", .secondary)
      }
    case .instructor(let closed):
      symbol("questionmark.bubble.fill", closed ? .secondary : .orange)
    case .question(let number):
      ZStack {
        Circle().fill(Color.accentColor)
        if let number {
          Text(number).font(.system(size: 10, weight: .bold).monospacedDigit())
            .foregroundStyle(.white)
        } else {
          Image(systemName: "mappin").font(.system(size: 9, weight: .bold)).foregroundStyle(.white)
        }
      }
    case .entry(let kind):
      switch kind {
      case "summary": symbol("brain", .purple, badge: true)
      case "message": symbol("text.bubble.fill", .accentColor, badge: true)
      case "mark": symbol("paintbrush.pointed.fill", .blue, badge: true)
      case "grade": symbol("checkmark.seal.fill", .green)
      case "deduction": symbol("minus.circle.fill", .orange)
      default: symbol("info.circle.fill", .secondary)
      }
    }
  }

  private func symbol(_ name: String, _ tint: Color, badge: Bool = false) -> some View {
    Image(systemName: name)
      .font(.system(size: badge ? 9 : 14, weight: .semibold))
      .foregroundStyle(tint)
      .frame(width: Self.icon, height: Self.icon)
      .background {
        if badge { Circle().fill(tint.opacity(0.16)) }
      }
  }

  @ViewBuilder private var content: some View {
    switch item.kind {
    case .step(let state, let count):
      HStack(spacing: 6) {
        Text(item.text)
          .foregroundStyle(state == .running ? AnyShapeStyle(.primary) : AnyShapeStyle(.secondary))
          .lineLimit(2)
        if count > 1 {
          Text("×\(count)")
            .font(.caption2.weight(.semibold).monospacedDigit())
            .padding(.horizontal, 5).padding(.vertical, 1)
            .background(.quaternary, in: Capsule())
            .foregroundStyle(.secondary)
        }
        if !item.toolErrors.isEmpty {
          Spacer(minLength: 4)
          Image(systemName: "chevron.right")
            .font(.caption.weight(.semibold))
            .foregroundStyle(.secondary)
            .accessibilityHidden(true)
        }
      }
      .font(.callout)
    case .instructor(let closed):
      HStack {
        VStack(alignment: .leading, spacing: 3) {
          Text(closed ? "Question closed" : "Waiting for instructor")
            .font(.callout.weight(.semibold))
          Text(item.text).font(.callout).foregroundStyle(.secondary).lineLimit(2)
        }
        Spacer(minLength: 0)
        Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
      }
    case .question(let number):
      VStack(alignment: .leading, spacing: 1) {
        if let number {
          Text("QUESTION \(number)")
            .font(.caption2.weight(.semibold)).foregroundStyle(Color.accentColor)
        }
        Text(item.text).font(.callout.weight(.semibold)).textSelection(.enabled)
      }
    case .entry(let kind):
      switch kind {
      case "summary":
        Text(item.text).font(.callout).italic().foregroundStyle(.secondary)
          .textSelection(.enabled)
      case "message":
        Text(item.text).font(.callout).textSelection(.enabled)
          .padding(.horizontal, 10).padding(.vertical, 7)
          .frame(maxWidth: .infinity, alignment: .leading)
          .background(.quaternary.opacity(0.55), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
      case "grade", "deduction", "mark":
        result(kind)
      default:
        Text(item.text).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
      }
    }
  }

  /// Grades, deductions and marks: a bold first line with any detail below.
  private func result(_ kind: String) -> some View {
    let lines = item.text.split(separator: "\n", maxSplits: 1).map(String.init)
    let tint: Color = kind == "grade" ? .green : kind == "deduction" ? .orange : .blue
    return VStack(alignment: .leading, spacing: 3) {
      Text(lines.first ?? "").font(.callout.weight(.semibold))
      if lines.count > 1 {
        Text(lines[1]).font(.callout).foregroundStyle(.secondary)
      }
    }
    .textSelection(.enabled)
    .padding(.horizontal, 10).padding(.vertical, 7)
    .frame(maxWidth: .infinity, alignment: .leading)
    .background(tint.opacity(0.1), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
    .overlay {
      RoundedRectangle(cornerRadius: 9, style: .continuous).strokeBorder(tint.opacity(0.25))
    }
  }
}

struct ToolErrorSheet: View {
  let title: String
  let errors: [String?]
  @Environment(\.dismiss) private var dismiss

  var body: some View {
    NavigationStack {
      ScrollView {
        VStack(alignment: .leading, spacing: 16) {
          Label {
            Text(title).font(.headline)
          } icon: {
            Image(systemName: "xmark.circle.fill").foregroundStyle(.red)
          }
          .accessibilityAddTraits(.isHeader)

          ForEach(errors.indices, id: \.self) { index in
            VStack(alignment: .leading, spacing: 6) {
              if errors.count > 1 {
                Text("Failed attempt \(index + 1)")
                  .font(.subheadline.weight(.semibold))
                  .accessibilityAddTraits(.isHeader)
              }
              errorMessage(errors[index])
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .background(.quaternary, in: RoundedRectangle(cornerRadius: 8))
            }
          }
        }
        .padding(20)
      }
      .frame(maxHeight: .infinity)
      .navigationTitle("Tool Call Error")
      .toolbar {
        ToolbarItem(placement: .confirmationAction) {
          Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 520, height: 420)
  }

  @ViewBuilder private func errorMessage(_ detail: String?) -> some View {
    if let detail, !detail.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
      Text(verbatim: detail).font(.callout.monospaced())
    } else {
      Text("This tool failed without reporting an error message.").foregroundStyle(.secondary)
    }
  }
}

#Preview("Activity") {
  let json = """
    {"index":0,"status":"grading","startedAt":\(Date.now.timeIntervalSince1970 * 1000 - 57000),"log":[
    {"kind":"status","text":"Reading submission"},
    {"kind":"status","text":"Starting Codex"},
    {"kind":"status","text":"Grading submission"},
    {"kind":"summary","text":"Reading the reports and repository before grading each question."},
    {"kind":"question","text":"Assessing Q1 · III. Technical Solutions & Design"},
    {"kind":"tool","text":"Reading submitted repository","status":"succeeded"},
    {"kind":"tool","text":"Using list grading files","status":"succeeded"},
    {"kind":"tool","text":"Using execute grading command","status":"succeeded"},
    {"kind":"tool","text":"Using execute grading command","status":"succeeded"},
    {"kind":"tool","text":"Reading submitted repository","status":"failed",
      "toolError":"GitHub returned 403 Forbidden for example/student-project"},
    {"kind":"tool","text":"Reading submitted repository","status":"failed",
      "toolError":"GitHub returned 404 Not Found for example/student-project"},
    {"kind":"message","text":"All three reports name Group 19. I'm checking the setup instructions."},
    {"kind":"deduction","text":"Q1 · Technical Solutions · 8/10 · −2\\nSetup fails on a clean machine."},
    {"kind":"question","text":"Assessing Q2 · IV. Testing"},
    {"kind":"tool","text":"Using run grading code","status":"succeeded"},
    {"kind":"tool","text":"Using execute grading command","status":"running"}
    ]}
    """
  let job = try? JSONDecoder().decode(Job.self, from: Data(json.utf8))
  return ActivityLog(job: job).frame(width: 340, height: 720)
}
