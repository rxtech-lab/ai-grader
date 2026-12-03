import AppKit
import GraderKit
import SwiftUI

/// The inspector beside the submission, mirroring the web UI's Grades / Activity panel.
/// Content is built in lazy stacks so only the visible cards are laid out while scrolling.
struct GradesView: View {
  enum Pane: String, CaseIterable, Identifiable {
    case grades = "Grades"
    case activity = "Activity"
    var id: Self { self }
  }
  @ObservedObject var model: Workspace
  @Binding var pane: Pane
  @FocusState private var focused: EditKey?
  @State private var marking: MarkSelection?
  @State private var question: QuestionSelection?
  @State private var displayScale: DisplayScaleSelection?
  @State private var scrollTarget: Int?

  var body: some View {
    InspectorScrollSample.active?.inspectorBodies += 1
    return VStack(spacing: 0) {
      Picker("Inspector", selection: $pane) {
        ForEach(Pane.allCases) { pane in
          if pane == .activity, let row = model.review.current,
            model.review.jobs[row.queue]?.active == true {
            Label(pane.rawValue, systemImage: "circle.fill").tag(pane)
          } else {
            Text(pane.rawValue).tag(pane)
          }
        }
      }
      .pickerStyle(.segmented)
      .labelsHidden()
      .padding(.horizontal, 16).padding(.vertical, 10)
      Divider()
      Group {
        if let row = model.review.current, let snap = model.review.session {
          switch pane {
          case .grades: grades(row, snap)
          case .activity: ActivityLog(job: model.review.jobs[row.queue])
          }
        } else {
          ContentUnavailableView("No Student Selected", systemImage: "person.crop.circle")
        }
      }
      .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
    .onChange(of: pane, initial: true) { _, pane in
      guard InspectorScrollLog.enabled else { return }
      let job = model.review.current.flatMap { model.review.jobs[$0.queue] }
      InspectorScrollLog.write("pane=\(pane.rawValue) questions=\(model.review.session?.homework.questions.count ?? 0)"
        + " activityLines=\(job?.log?.count ?? 0) grading=\(job?.active == true)")
    }
    .onChange(of: focused) { previous, current in
      if let previous, previous.row == model.review.selected,
        let draft = model.drafts[previous], draft.error == nil {
        model.submit(previous)
      }
      if let current { model.focusCriterion = current.criterion }
    }
    .onChange(of: model.focusRevision) { _, _ in
      guard let target = model.focusCriterion, let key = model.key(target) else {
        focused = nil
        return
      }
      pane = .grades
      // Cards are built lazily: scroll the criterion into view before focusing its field.
      scrollTarget = target
      Task { @MainActor in
        await Task.yield()
        if model.key(target) == key { focused = key }
      }
    }
    .sheet(item: $marking) { MarkEditor(model: model, selection: $0) }
    .sheet(item: $question) { QuestionSheet(selection: $0) }
    .sheet(item: $displayScale) { selection in
      DisplayTotalSheet(selection: selection) { total in
        model.displayTotals[selection.id] = total
      }
    }
  }

  private func grades(_ row: Row, _ snap: Snapshot) -> some View {
    let grades = InspectorScrollSample.measure(\.gradeLookup) { model.review.gradesByIndex(row) }
    let record = model.review.record(row)
    let job = model.review.jobs[row.queue]
    let live = job?.active == true ? job : nil
    let displayKey = model.displayKey
    let displayTotal = model.displayTotal
    let displayed = model.review.displayedScores(
      row, grades: grades, homework: snap.homework, book: model.book, drafts: model.drafts)
    let scores = ReviewScores(displayed, homework: snap.homework, displayTotal: displayTotal)
    return ScrollViewReader { proxy in
      ScrollView {
        LazyVStack(alignment: .leading, spacing: 12) {
          VStack(alignment: .leading, spacing: 2) {
            Text(row.name).font(.title3.weight(.semibold)).lineLimit(1)
            Text(row.displayId).font(.caption).foregroundStyle(.secondary)
          }
          .padding(.horizontal, 4)
          ScoreSummary(
            scores: scores, questionCount: snap.homework.questions.count, scaled: displayTotal != nil,
            complete: record?.complete == true, grading: live != nil,
            editDisplayTotal: {
              displayScale = DisplayScaleSelection(
                id: displayKey, name: snap.homework.name, original: snap.homework.totalPoints, custom: displayTotal)
            })
          if job?.status == "error", let message = job?.error {
            Notice(symbol: "xmark.octagon.fill", tint: .red, title: nil, text: message)
          }
          if let evidence = record?.memberEvidence {
            Notice(
              symbol: "info.circle.fill", tint: .blue, title: "Group membership", text: evidence)
          }
          if let feedback = record?.feedback, !feedback.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
              Text("OVERALL FEEDBACK").font(.caption2.weight(.semibold))
                .foregroundStyle(.secondary)
              Text(feedback).textSelection(.enabled)
            }
            .padding(.horizontal, 4)
          }
          questionCards(row, snapshot: snap, grades: grades, scores: scores.byQuestion, live: live)
        }
        .padding(16)
        .traceInspectorScroll(.grades, items: snap.homework.questions.count)
      }
      .onChange(of: scrollTarget) { _, target in
        if let target { proxy.scrollTo(target, anchor: .top) }
        scrollTarget = nil
      }
    }
  }

  private func questionCards(
    _ row: Row, snapshot: Snapshot, grades: [Int: Grade], scores: [Int: Double], live: Job?
  ) -> some View {
    let questions = snapshot.homework.questions
    let pagedFile = snapshot.files.first {
      $0.submission == row.submission && ($0.kind == "pdf" || $0.kind == "document")
    }
    return ForEach(questions.indices, id: \.self) { index in
      let item = questions[index]
      let grade = grades[index]
      let key = EditKey(book: model.book, route: model.activeRoute, row: row.id, criterion: index)
      let drawn = live?.drawings?[String(index)]
      let canEdit = row.record >= 0
      QuestionCard(
        index: index, question: item, grade: grade, score: scores[index],
        marks: drawn ?? grade?.annotations ?? [],
        pending: drawn != nil,
        assessing: live?.question == index && live?.grades?.contains { $0.index == index } != true,
        canEdit: canEdit, canAddMark: canEdit && grade != nil && pagedFile != nil,
        scoreField: {
          scoreField(row: row, question: item, key: key, grade: grade, grading: live != nil)
        },
        viewQuestion: { question = QuestionSelection(index: index, question: item) },
        jump: { position, mark in
          model.documentMark = MarkSelection(key: key, mark: mark, position: position)
        },
        edit: { position, mark in
          let edit = MarkSelection(key: key, mark: mark, position: position)
          model.documentMark = edit
          marking = edit
        },
        add: {
          guard let pagedFile else { return }
          marking = MarkSelection(key: key, mark: Mark(file: pagedFile.key, page: 1))
        }
      )
      .id(index)
    }
  }

  @ViewBuilder private func scoreField(
    row: Row, question: Question, key: EditKey, grade: Grade?, grading: Bool
  ) -> some View {
    let index = key.criterion
    let score = grade?.score.formatted(.number.grouping(.never)) ?? ""
    HStack(spacing: 4) {
      if grading && model.drafts[key] == nil {
        Text(score.isEmpty ? "—" : score).monospacedDigit()
          .accessibilityLabel("\(question.title) score").accessibilityValue(score)
          .accessibilityIdentifier("score-\(row.id)-\(index)")
      } else {
        TextField(
          "Score",
          text: Binding(
            get: { model.drafts[key]?.raw ?? score },
            set: { text in
              if text != (model.drafts[key]?.raw ?? score) { model.drafts[key] = Draft(text) }
            })
        )
        .labelsHidden()
        .textFieldStyle(.roundedBorder)
        .multilineTextAlignment(.trailing)
        .monospacedDigit()
        .accessibilityLabel("\(question.title) score")
        .accessibilityIdentifier("score-\(row.id)-\(index)")
        .focused($focused, equals: key)
        .disabled(row.record < 0)
        .onSubmit {
          _ = model.submit(key)
          focused = key
        }
        .frame(width: 56)
      }
      Text("/ \(question.totalPoints.formatted())").foregroundStyle(.secondary).monospacedDigit()
    }
    .font(.callout)
    if let message = model.drafts[key]?.error { FormError(message: message) }
  }
}

func scoreTint(_ score: Double, _ total: Double) -> Color {
  if total <= 0 || score / total >= 0.85 { return .green }
  return score / total >= 0.6 ? .orange : .red
}

private struct ScoreBar: View {
  let score: Double, total: Double
  var body: some View {
    ProgressView(value: total > 0 ? min(max(score / total, 0), 1) : 1)
      .progressViewStyle(.linear)
      .tint(scoreTint(score, total))
      .accessibilityHidden(true)
  }
}

private struct Chip: View {
  let text: String, tint: Color
  var body: some View {
    Text(text)
      .font(.caption.weight(.semibold).monospacedDigit())
      .padding(.horizontal, 8).padding(.vertical, 2)
      .background(tint.opacity(0.16), in: Capsule())
      .foregroundStyle(tint)
  }
}

private struct Card<Content: View>: View {
  var highlight = false
  @ViewBuilder var content: Content
  var body: some View {
    VStack(alignment: .leading, spacing: 8) { content }
      .padding(14)
      .frame(maxWidth: .infinity, alignment: .leading)
      .background(.background.secondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
      .overlay(
        RoundedRectangle(cornerRadius: 12, style: .continuous)
          .strokeBorder(highlight ? Color.accentColor : Color(nsColor: .separatorColor),
            lineWidth: highlight ? 2 : 0.5))
  }
}

private struct Notice: View {
  let symbol: String, tint: Color
  let title: String?
  let text: String
  var body: some View {
    Label {
      VStack(alignment: .leading, spacing: 2) {
        if let title { Text(title).fontWeight(.semibold) }
        Text(text).textSelection(.enabled)
      }
    } icon: {
      Image(systemName: symbol).foregroundStyle(tint)
    }
    .font(.callout)
    .padding(12)
    .frame(maxWidth: .infinity, alignment: .leading)
    .background(tint.opacity(0.1), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
  }
}

/// The "Final score" card at the top of the Grades pane.
private struct ScoreSummary: View {
  let scores: ReviewScores
  let questionCount: Int
  let scaled: Bool
  let complete: Bool
  let grading: Bool
  let editDisplayTotal: () -> Void
  var body: some View {
    let final = scores.final
    let earned = scores.earned.formatted()
    let possible = scores.possible.formatted()
    let gradedCount = scores.byQuestion.count
    VStack(alignment: .leading, spacing: 6) {
      HStack {
        Text(scaled ? "SCALED SCORE" : "FINAL SCORE")
          .font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
        Spacer(minLength: 4)
        Button(action: editDisplayTotal) {
          Image(systemName: "slider.horizontal.3")
        }
        .buttonStyle(.borderless)
        .help("Set display total")
        .accessibilityLabel("Set display total")
        .accessibilityIdentifier("set-display-total")
      }
      HStack(alignment: .firstTextBaseline, spacing: 6) {
        Text(final.formatted(.number.precision(.fractionLength(0...2))))
          .font(.system(size: 40, weight: .bold, design: .rounded)).monospacedDigit()
          .contentTransition(.numericText(value: final))
          .animation(.smooth, value: final)
        Text("/ \(scores.total.formatted())").font(.title3).foregroundStyle(.secondary)
      }
      .accessibilityElement(children: .combine)
      .accessibilityIdentifier("overall-score")
      HStack(spacing: 8) {
        Text("\(earned) of \(possible) points · \(gradedCount)/\(questionCount) questions")
          .font(.caption).foregroundStyle(.secondary)
        if grading {
          Chip(text: "Grading…", tint: .accentColor)
        } else if complete {
          Chip(text: "Complete", tint: .green)
        } else if !scores.byQuestion.isEmpty {
          Chip(text: "Partial", tint: .orange)
        }
      }
    }
    .padding(16)
    .frame(maxWidth: .infinity, alignment: .leading)
    .background(
      LinearGradient(
        colors: [Color.accentColor.opacity(0.16), Color.accentColor.opacity(0.04)],
        startPoint: .topLeading, endPoint: .bottomTrailing),
      in: RoundedRectangle(cornerRadius: 14, style: .continuous)
    )
  }
}

private struct DisplayScaleSelection: Identifiable {
  let id: HomeworkDisplayKey
  let name: String
  let original: Double
  let custom: Double?
}

private struct DisplayTotalSheet: View {
  let selection: DisplayScaleSelection
  let apply: (Double?) -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var points: String

  init(selection: DisplayScaleSelection, apply: @escaping (Double?) -> Void) {
    self.selection = selection
    self.apply = apply
    _points = State(initialValue: (selection.custom ?? selection.original)
      .formatted(.number.grouping(.never).precision(.fractionLength(0...16))))
  }

  var body: some View {
    let total = Draft(points).score(upTo: .greatestFiniteMagnitude).flatMap { $0 > 0 ? $0 : nil }
    return NavigationStack {
      Form {
        Section {
          LabeledContent("Homework", value: selection.name)
          TextField("Display total", text: $points)
            .accessibilityIdentifier("display-total-points")
        } footer: {
          Text("Scales the overall score for every student in this homework during this app session.")
        }
        if selection.custom != nil {
          Section {
            Button("Use Original Total") { save(nil) }
          }
        }
      }
      .formStyle(.grouped)
      .navigationTitle("Display Total")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Apply") {
            if let total { save(total == selection.original ? nil : total) }
          }
          .keyboardShortcut(.defaultAction)
          .disabled(total == nil)
        }
      }
    }
    .sheetFrame(width: 420, height: 280)
  }

  private func save(_ total: Double?) {
    apply(total)
    dismiss()
  }
}

/// One rubric criterion: score, feedback, and its marks.
private struct QuestionCard<ScoreField: View>: View {
  let index: Int
  let question: Question
  let grade: Grade?
  let score: Double?
  let marks: [Mark]
  let pending: Bool
  let assessing: Bool
  let canEdit: Bool
  let canAddMark: Bool
  @ViewBuilder let scoreField: () -> ScoreField
  let viewQuestion: () -> Void
  let jump: (Int, Mark) -> Void
  let edit: (Int, Mark) -> Void
  let add: () -> Void
  var body: some View {
    InspectorScrollSample.active?.questionBodies += 1
    return Card(highlight: assessing) {
      if assessing { ProgressView().progressViewStyle(.linear).controlSize(.small) }
      HStack(alignment: .firstTextBaseline, spacing: 8) {
        VStack(alignment: .leading, spacing: 2) {
          Text("Q\(index + 1) · \(question.title)").font(.subheadline.weight(.bold))
            .fixedSize(horizontal: false, vertical: true)
          Text(
            score.map { "\($0.formatted()) of \(question.totalPoints.formatted()) points" }
              ?? (assessing ? "Grading now" : "Awaiting grade")
          )
          .font(.caption).foregroundStyle(.secondary)
        }
        Spacer(minLength: 4)
        Button(action: viewQuestion) {
          Image(systemName: "doc.text")
        }
        .buttonStyle(.borderless)
        .help("View question")
        .accessibilityLabel("View question \(index + 1)")
        scoreField()
      }
      if let score {
        ScoreBar(score: score, total: question.totalPoints)
        let lost = question.totalPoints - score
        if lost > 1e-9 {
          Text("\(lost.formatted()) \(lost == 1 ? "point" : "points") deducted")
            .font(.callout.weight(.semibold)).foregroundStyle(.orange)
        }
      }
      if let feedback = grade?.feedback, !feedback.isEmpty {
        Text(feedback).font(.callout).textSelection(.enabled)
          .fixedSize(horizontal: false, vertical: true)
      }
      if !marks.isEmpty {
        LazyVStack(spacing: 4) {
          ForEach(marks.indices, id: \.self) { position in
            let mark = marks[position]
            MarkRow(
              mark: mark, pending: pending, canEdit: canEdit && !pending && grade != nil,
              jump: { jump(position, mark) }, edit: { edit(position, mark) })
          }
        }
      }
      if canAddMark {
        Button("Add Mark", systemImage: "text.bubble", action: add)
          .buttonStyle(.borderless)
          .font(.callout)
      }
    }
  }
}

private struct MarkRow: View {
  let mark: Mark
  let pending: Bool
  let canEdit: Bool
  let jump: () -> Void
  let edit: () -> Void
  var body: some View {
    InspectorScrollSample.active?.markBodies += 1
    let deducted = (mark.deducted ?? 0) > 0
    return HStack(spacing: 8) {
      Image(systemName: deducted ? "minus.circle.fill" : "checkmark.circle.fill")
        .foregroundStyle(deducted ? .orange : .green)
      Button(action: jump) {
        VStack(alignment: .leading, spacing: 1) {
          (Text(deducted ? "−\((mark.deducted ?? 0).formatted()) " : "").bold()
            + Text(mark.part.map { "\($0) " } ?? "").bold()
            + Text(mark.note?.isEmpty == false ? mark.note! : "Marked answer"))
            .font(.callout).lineLimit(1)
          Text(
            (mark.file.split(separator: "/").last.map(String.init) ?? mark.file)
              + (mark.textStart != nil ? "" : " · page \(mark.page)")
          )
          .font(.caption).foregroundStyle(.secondary).lineLimit(1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
      }
      .buttonStyle(.plain)
      .help(mark.note ?? "")
      HStack(spacing: 2) {
        Button(action: jump) { Image(systemName: "mappin.and.ellipse") }
          .help("Show in submission")
        if canEdit {
          Button(action: edit) { Image(systemName: "pencil") }
            .help("Edit mark and deduction")
        }
      }
      .buttonStyle(.borderless)
      .foregroundStyle(.secondary)
    }
    .padding(.vertical, 6).padding(.horizontal, 8)
    .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
    .opacity(pending ? 0.75 : 1)
  }
}

/// Live agent activity for one hand-in. Follows new output unless scrolled away.
private struct ActivityLog: View {
  let job: Job?
  @State private var follow = true
  var body: some View {
    if let job, job.status != "idle" {
      let log = job.log ?? []
      VStack(spacing: 0) {
        HStack(spacing: 8) {
          Chip(
            text: job.status,
            tint: job.status == "error" ? .red : job.status == "done" ? .green : .accentColor)
          if let started = job.startedAt {
            TimelineView(.periodic(from: .now, by: 1)) { context in
              let end = job.finishedAt ?? context.date.timeIntervalSince1970 * 1000
              let seconds = max(0, Int((end - started) / 1000))
              Text(String(format: "%d:%02d", seconds / 60, seconds % 60))
                .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
          }
          Spacer()
          Toggle("Follow", isOn: $follow).toggleStyle(.button).controlSize(.small)
        }
        .padding(.horizontal, 16).padding(.vertical, 8)
        Divider()
        ScrollViewReader { proxy in
          ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
              ForEach(log.indices, id: \.self) { index in
                LogEntry(line: log[index])
              }
              if job.active {
                ProgressView().progressViewStyle(.linear).padding(.vertical, 10)
              }
              Color.clear.frame(height: 1).id("end")
            }
            .padding(.horizontal, 16).padding(.vertical, 10)
            .traceInspectorScroll(.activity, items: log.count)
          }
          .onAppear { if follow { proxy.scrollTo("end", anchor: .bottom) } }
          .onChange(of: log.count) { _, _ in
            if follow { proxy.scrollTo("end", anchor: .bottom) }
          }
          .onChange(of: follow) { _, enabled in
            if enabled { proxy.scrollTo("end", anchor: .bottom) }
          }
        }
      }
    } else {
      ContentUnavailableView(
        "No Activity", systemImage: "waveform.path.ecg",
        description: Text("No grading activity for this hand-in yet."))
    }
  }
}

private struct LogEntry: View {
  let line: LogLine
  private var style: (symbol: String, tint: Color?) {
    switch line.kind {
    case "summary": return ("brain", .secondary)
    case "message": return ("bubble.left", nil)
    case "question": return ("mappin.and.ellipse", .accentColor)
    case "mark": return ("paintbrush.pointed", .blue)
    case "grade": return ("checkmark.circle.fill", .green)
    case "deduction": return ("minus.circle.fill", .orange)
    default: return ("info.circle", .secondary)
    }
  }
  var body: some View {
    InspectorScrollSample.active?.activityBodies += 1
    return HStack(alignment: .firstTextBaseline, spacing: 8) {
      Image(systemName: style.symbol).frame(width: 16)
      Text(line.text)
        .italic(line.kind == "summary")
        .fontWeight(line.kind == "grade" || line.kind == "deduction" ? .semibold : nil)
        .textSelection(.enabled)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
    .font(.callout)
    .foregroundStyle(style.tint.map { AnyShapeStyle($0) } ?? AnyShapeStyle(.primary))
    .padding(.vertical, 4)
  }
}

struct QuestionSelection: Identifiable {
  let id = UUID()
  let index: Int
  let question: Question
}

/// Read-only view of a rubric question, opened from a question card.
private struct QuestionSheet: View {
  let selection: QuestionSelection
  @Environment(\.dismiss) var dismiss
  var body: some View {
    NavigationStack {
      Form {
        Section {
          QuestionBody(question: selection.question)
        } header: {
          Text("\(selection.question.totalPoints.formatted()) points")
        }
        ForEach(Array((selection.question.questions ?? []).enumerated()), id: \.offset) { offset, part in
          Section {
            QuestionBody(question: part)
          } header: {
            Text("Part \(offset + 1) · \(part.title) · \(part.totalPoints.formatted()) pts")
          }
        }
      }
      .formStyle(.grouped)
      .navigationTitle("Q\(selection.index + 1) · \(selection.question.title)")
      .toolbar {
        ToolbarItem(placement: .confirmationAction) {
          Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
        }
      }
    }
    .sheetFrame(width: 560, height: 560)
  }
}

private struct QuestionBody: View {
  let question: Question
  var body: some View {
    let text = question.description.trimmingCharacters(in: .whitespacesAndNewlines)
    if !text.isEmpty {
      Text((try? AttributedString(
        markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
        ?? AttributedString(text))
        .textSelection(.enabled)
    } else if question.questions?.isEmpty != false {
      Text("No question text.").foregroundStyle(.secondary)
    }
    ForEach(Array((question.options ?? []).enumerated()), id: \.offset) { offset, option in
      LabeledContent(String(UnicodeScalar(UInt8(65 + offset % 26)))) { Text(option) }
    }
    if let answer = question.answer, !answer.isEmpty {
      LabeledContent("Answer") { Text(answer).textSelection(.enabled) }
    }
  }
}
