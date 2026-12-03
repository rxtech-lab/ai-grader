import AppKit
import GraderKit
import SwiftUI

extension EditorView {
  var chatWindow: some View {
    chat
      .frame(minWidth: 480, idealWidth: 720, maxWidth: .infinity,
             minHeight: 480, idealHeight: 760, maxHeight: .infinity)
      .navigationTitle(editor.rawValue)
      .overlay(alignment: .top) {
        Group {
          if exporting {
            StatusOverlay(text: "Saving export…")
          } else if busy && !progress.isEmpty && progress != "Working…" {
            StatusOverlay(text: progress)
          } else if let savedExport {
            SavedOverlay(url: savedExport)
          }
        }
        .padding(.top, 14).padding(.horizontal, 20)
      }
      .animation(.smooth(duration: 0.2), value: savedExport)
      .task(id: savedExport) {
        guard savedExport != nil, (try? await Task.sleep(for: .seconds(5))) != nil else { return }
        savedExport = nil
      }
      .task {
        currentPath = model.activeRoute
        currentBook = model.book
        currentCourse = model.course
        composing = true
        do { try await load() } catch { self.error = error.localizedDescription }
      }
      .sheet(item: $openTable) { table in MarksSheet(table: table) { savedExport = $0 } }
      .alert(
        "Save Export Recipe",
        isPresented: Binding(get: { recipe != nil }, set: { if !$0 { recipe = nil } }),
        presenting: recipe
      ) { table in
        TextField("Recipe name", text: $name)
        Button("Cancel", role: .cancel) {}
        Button("Save") { saveRecipe(table) }
          .disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
      } message: { _ in
        Text("Reuse this selection later from Saved Exports.")
      }
  }

  var chat: some View {
    VStack(spacing: 0) {
      if messages.isEmpty { idle } else { transcript }
      if !error.isEmpty {
        FormError(message: error)
          .frame(maxWidth: assistantColumn, alignment: .leading)
          .padding(.horizontal, 20).padding(.top, 8)
      }
      composer
    }
  }

  var courseName: String? {
    let id = model.review.session?.homework.classId ?? model.course
    return model.courses.first { $0.id == id }?.label
  }

  var idle: some View {
    let homework = model.review.session?.homework.name
    return AssistantIdleView(
      homework: homework, course: courseName,
      suggestions: Suggestion.list(homework: homework != nil, course: model.course != nil)
    ) { prompt in
      work { try await sendChat(prompt) }
    }
    .disabled(busy)
  }

  var transcript: some View {
    ScrollViewReader { proxy in
      ScrollView {
        LazyVStack(alignment: .leading, spacing: 22) {
          ForEach(messages) { messageRow($0).id($0.id) }
        }
        .frame(maxWidth: assistantColumn, alignment: .leading)
        .padding(20)
        .frame(maxWidth: .infinity)
      }
      .onChange(of: messages.last?.text.count) { _, _ in scrollToEnd(proxy) }
      .onChange(of: messages.last?.tables.count) { _, _ in scrollToEnd(proxy) }
      .onChange(of: messages.count) { _, _ in scrollToEnd(proxy) }
    }
  }

  func scrollToEnd(_ proxy: ScrollViewProxy) {
    if let last = messages.last { proxy.scrollTo(last.id, anchor: .bottom) }
  }

  @ViewBuilder func messageRow(_ entry: ChatEntry) -> some View {
    if entry.role == "user" {
      UserBubble(text: entry.text)
    } else {
      reply(entry)
    }
  }

  func reply(_ entry: ChatEntry) -> some View {
    VStack(alignment: .leading, spacing: 8) {
      Label("Assistant", systemImage: "sparkles")
        .font(.callout.weight(.semibold)).foregroundStyle(.tint)
      if !entry.text.isEmpty { MarkdownText(source: entry.text).equatable() }
      if streaming && entry.id == messages.last?.id { StreamingDots().padding(.vertical, 4) }
      ForEach(entry.tables) { table in
        MarksCard(table: table) {
          openTable = table
        } export: { format in
          exportMarks(table, format)
        } saveRecipe: {
          name = table.title
          recipe = table
        }
        .padding(.top, 4)
      }
    }
    .font(.system(size: 14))
    .lineSpacing(2)
    .frame(maxWidth: .infinity, alignment: .leading)
  }

  func exportMarks(_ table: MarksTable, _ format: ExportFormat) {
    savedExport = nil
    Task {
      defer { exporting = false }
      do {
        savedExport = try await table.save(format) { exporting = true }
      } catch { self.error = error.localizedDescription }
    }
  }

  func saveRecipe(_ table: MarksTable) {
    let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
    work("Saving recipe…") {
      try await model.action("/api/export/saved", values: ["name": name, "plan": table.plan])
      try await load()
    }
  }

  func marksTable(title: String, plan: [String: Any]) async throws -> MarksTable {
    try MarksTable(title: title, plan: plan, data: await bytes("/api/export/preview", ["plan": plan]))
  }

  func openSaved(_ entry: [String: Any]) {
    guard let saved = entry["plan"] as? [String: Any] else { return }
    let title = entry["name"] as? String ?? "Saved export"
    work("Opening saved export…") {
      let table = try await marksTable(title: title, plan: saved)
      messages.append(ChatEntry(role: "assistant", text: "Here is your saved export.", tables: [table]))
      plan = saved
    }
  }

  var canSend: Bool { !busy && !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
  func sendDraft() {
    guard canSend else { return }
    let text = draft
    draft = ""
    work { try await sendChat(text) }
  }

  var composer: some View {
    let shape = RoundedRectangle(cornerRadius: 22, style: .continuous)
    let subject = model.review.session?.homework.name ?? courseName ?? "your gradebook"
    return VStack(alignment: .leading, spacing: 14) {
      TextField("Message", text: $draft, prompt: Text("Ask about \(subject)…"), axis: .vertical)
        .textFieldStyle(.plain)
        .font(.system(size: 15))
        .lineLimit(1...8)
        .focused($composing)
        .onSubmit(sendDraft)
        .padding(.horizontal, 4).padding(.top, 2)
      HStack(spacing: 6) {
        agentMenu
        modelMenu
        if !entries.isEmpty { savedMenu }
        Spacer(minLength: 8)
        Button(action: sendDraft) {
          Image(systemName: "arrow.up")
            .font(.system(size: 14, weight: .bold))
            .foregroundStyle(canSend ? AnyShapeStyle(.white) : AnyShapeStyle(.tertiary))
            .frame(width: 30, height: 30)
            .background(canSend ? AnyShapeStyle(.tint) : AnyShapeStyle(.primary.opacity(0.08)), in: Circle())
        }
        .buttonStyle(.plain)
        .disabled(!canSend)
        .help("Send")
        .accessibilityLabel("Send")
      }
    }
    .padding(12)
    .contentShape(shape)
    .onTapGesture { composing = true }
    .glassSurface(cornerRadius: 22)
    .overlay(
      shape.strokeBorder(
        composing ? AnyShapeStyle(.tint.opacity(0.6)) : AnyShapeStyle(.primary.opacity(0.12)), lineWidth: 1)
        .allowsHitTesting(false)
    )
    .animation(.smooth(duration: 0.15), value: composing)
    .frame(maxWidth: assistantColumn)
    .padding(.horizontal, 20).padding(.top, 12).padding(.bottom, 20)
  }
  var savedMenu: some View {
    Menu {
      ForEach(entries.indices, id: \.self) { index in
        Button(entries[index]["name"] as? String ?? "Export") { openSaved(entries[index]) }
      }
    } label: {
      PillLabel(title: "Saved Exports", symbol: "bookmark")
    }
    .pillMenu()
    .disabled(busy)
    .help("Open a saved export")
  }
  static let agents = [("codex", "Codex"), ("claude", "Claude Code")]
  var agentMenu: some View {
    Menu {
      Picker("Agent", selection: $agent) {
        ForEach(Self.agents, id: \.0) { Text($0.1).tag($0.0) }
      }
      .pickerStyle(.inline)
      .labelsHidden()
    } label: {
      PillLabel(title: Self.agents.first { $0.0 == agent }?.1 ?? agent, symbol: "sparkles")
    }
    .pillMenu()
    .help("Choose the agent")
    .onChange(of: agent) { _, _ in modelName = "" }
  }
  var modelMenu: some View {
    let models = model.modelCatalog[agent] ?? []
    return Menu {
      Picker("Model", selection: $modelName) {
        Text("Default").tag("")
        if !models.isEmpty { Divider() }
        ForEach(models) { Text($0.label).tag($0.id) }
        if !modelName.isEmpty && !models.contains(where: { $0.id == modelName }) {
          Text(modelName).tag(modelName)
        }
      }
      .pickerStyle(.inline)
      .labelsHidden()
      if models.isEmpty {
        Divider()
        Button(catalogError.isEmpty ? "Loading Models…" : "Reload Models") {
          Task { await loadCatalog(reload: true) }
        }
        .disabled(catalogError.isEmpty)
      }
    } label: {
      PillLabel(title: models.label(for: modelName, empty: "Default model"))
    }
    .pillMenu()
    .help(catalogError.isEmpty ? "Choose the model" : catalogError)
    .task(id: agent) { await loadCatalog() }
  }
  func loadCatalog(reload: Bool = false) async {
    catalogError = ""
    do { try await model.loadModels(agent, reload: reload) } catch {
      catalogError = error.localizedDescription
    }
  }

  func sendChat(_ text: String) async throws {
    guard let client = model.client else { throw GraderError("Start the service.") }
    messages.append(ChatEntry(role: "user", text: text))
    var context: [String: Any] = [:]
    if let course = model.course { context["classId"] = course }
    if let homework = model.review.session?.homework {
      context["classId"] = homework.classId
      context["homeworkId"] = homework.id
    }
    if let plan { context["exportDraft"] = plan }
    let payload: [String: Any] = [
      "agent": agent, "model": modelName, "nativeExports": true,
      "messages": messages.map { ["role": $0.role, "text": $0.text] },
      "context": String(data: try JSONSerialization.data(withJSONObject: context), encoding: .utf8) ?? ""
    ]
    let body = try JSONSerialization.data(withJSONObject: payload)
    let index = messages.count
    messages.append(ChatEntry(role: "assistant", text: ""))
    streaming = true
    defer {
      streaming = false
      if messages[index].text.isEmpty && messages[index].tables.isEmpty { messages.remove(at: index) }
    }
    var shown: [[String: Any]] = []
    try await client.chat(body: body, generation: model.generation) { type, text in
      await MainActor.run {
        switch type {
        case "done": messages[index].text = text
        case "delta": messages[index].text += text
        case "marks":
          if let table = (try? JSONSerialization.jsonObject(with: Data(text.utf8))) as? [String: Any] {
            shown.append(table)
          }
        default: break
        }
      }
    }
    for item in shown {
      guard let selection = item["plan"] as? [String: Any] else { continue }
      let table = try await marksTable(title: item["title"] as? String ?? "", plan: selection)
      messages[index].tables.append(table)
      plan = selection
    }
  }
}

private struct StreamingDots: View {
  @Environment(\.accessibilityReduceMotion) private var reduceMotion

  var body: some View {
    TimelineView(.animation(minimumInterval: 0.25, paused: reduceMotion)) { timeline in
      let active = Int(timeline.date.timeIntervalSinceReferenceDate * 4) % 3
      HStack(spacing: 4) {
        ForEach(0..<3) { dot in
          Circle().frame(width: 5, height: 5)
            .opacity(reduceMotion || dot == active ? 1 : 0.35)
        }
      }
    }
    .foregroundStyle(.secondary)
    .accessibilityElement(children: .ignore)
    .accessibilityLabel("Assistant is responding")
  }
}
