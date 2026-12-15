import AppKit
import GraderKit
import SwiftUI
import UniformTypeIdentifiers

extension EditorView {
  private var session: AssistantSession { model.assistant }
  private var messages: [ChatEntry] { session.messages }
  private var chatBusy: Bool { busy || session.streaming }

  var chatWindow: some View {
    chat
      .frame(minWidth: 480, idealWidth: 720, maxWidth: .infinity,
             minHeight: 480, idealHeight: 760, maxHeight: .infinity)
      .navigationTitle(editor.rawValue)
      .toolbar {
        if #available(macOS 26, *) {
          ToolbarItem(placement: .primaryAction) {
            newChatButton
          }
          .sharedBackgroundVisibility(.hidden)
        } else {
          ToolbarItem(placement: .primaryAction) {
            newChatButton
          }
        }
      }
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
        await model.refreshAgentCatalog()
        do {
          try session.restore(book: currentBook, support: model.supportDirectory)
          try await load()
        } catch { self.error = error.localizedDescription }
      }
      .sheet(item: $openTable) { table in MarksSheet(table: table) { savedExport = $0 } }
      .sheet(item: $failedTool) { call in
        ToolErrorSheet(title: call.title, errors: [call.error])
      }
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

  var newChatButton: some View {
    Button {
      do {
        try session.newChat()
        savedExport = nil
        error = ""
        composing = true
      } catch { self.error = error.localizedDescription }
    } label: {
      Label("New Chat", systemImage: "square.and.pencil")
        .labelStyle(.titleAndIcon)
    }
    .secondaryButtonStyle()
    .buttonBorderShape(.capsule)
    .help("New Chat")
    .disabled(chatBusy || exporting || (messages.isEmpty && session.draft.isEmpty && session.attachments.isEmpty))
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
    .disabled(chatBusy)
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
      .onChange(of: messages.last?.tools.count) { _, _ in scrollToEnd(proxy) }
      .onChange(of: messages.count, initial: true) { _, _ in scrollToEnd(proxy) }
    }
  }

  func scrollToEnd(_ proxy: ScrollViewProxy) {
    if let last = messages.last { proxy.scrollTo(last.id, anchor: .bottom) }
  }

  @ViewBuilder func messageRow(_ entry: ChatEntry) -> some View {
    if entry.role == "user" {
      UserBubble(text: entry.text, fileNames: entry.fileNames ?? [])
    } else {
      reply(entry)
    }
  }

  func reply(_ entry: ChatEntry) -> some View {
    VStack(alignment: .leading, spacing: 8) {
      Label("Assistant", systemImage: "sparkles")
        .font(.callout.weight(.semibold)).foregroundStyle(.tint)
      ForEach(entry.tools) { call in
        ToolCallCard(call: call) { failedTool = call }
      }
      if !entry.text.isEmpty { MarkdownText(source: entry.text).equatable() }
      if session.streaming && entry.id == messages.last?.id { StreamingDots().padding(.vertical, 4) }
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

  func exportMarks(_ table: MarksTable, _ format: ExportChoice) {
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
    let session = session
    work("Opening saved export…") {
      let table = try await marksTable(title: title, plan: saved)
      guard model.assistant === session else { return }
      session.messages.append(ChatEntry(role: "assistant", text: "Here is your saved export.", tables: [table]))
      try session.save()
    }
  }

  var canSend: Bool {
    let hasText = !session.draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    return !chatBusy && (hasText || !session.attachments.isEmpty)
  }
  func sendDraft() {
    guard canSend else { return }
    let text = session.draft.trimmingCharacters(in: .whitespacesAndNewlines)
    session.draft = ""
    work { try await sendChat(text.isEmpty ? "Describe the attached files." : text) }
  }

  var composer: some View {
    @Bindable var session = session
    let shape = RoundedRectangle(cornerRadius: 22, style: .continuous)
    let subject = model.review.session?.homework.name ?? courseName ?? "your gradebook"
    return VStack(alignment: .leading, spacing: 14) {
      if !session.attachments.isEmpty {
        ScrollView(.horizontal, showsIndicators: false) {
          HStack(spacing: 6) {
            ForEach(session.attachments) { file in
              HStack(spacing: 6) {
                Label(file.name, systemImage: "doc").lineLimit(1).truncationMode(.middle)
                  .frame(maxWidth: 190)
                Button {
                  session.attachments.removeAll { $0.id == file.id }
                } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary) }
                  .buttonStyle(.plain).accessibilityLabel("Remove " + file.name)
              }
              .pill().help(file.name)
            }
          }
        }
      }
      ComposerTextView(
        text: $session.draft,
        placeholder: "Ask about \(subject)…",
        isFocused: $composing,
        onSend: sendDraft
      )
      .padding(.horizontal, 4).padding(.top, 2)
      HStack(spacing: 6) {
        ChatFilePicker { result in
          let chat = model.assistant
          work("Reading attachments…") {
            chat.attachments = try await ChatAttachment.adding(result.get(), to: chat.attachments)
            composing = true
          }
        }
        .disabled(chatBusy)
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
    .disabled(chatBusy)
    .help("Open a saved export")
  }
  var availableAgents: [(String, String)] {
    var list: [(String, String)] = [("codex", "Codex"), ("claude", "Claude Code")]
    for client in model.acpClients {
      list.append((client.agentKey, client.name))
    }
    return list
  }
  var agentMenu: some View {
    @Bindable var session = session
    let agent = session.agent
    let list = availableAgents
    return Menu {
      Picker("Agent", selection: $session.agent) {
        ForEach(list, id: \.0) { Text($0.1).tag($0.0) }
      }
      .pickerStyle(.inline)
      .labelsHidden()
    } label: {
      PillLabel(title: list.first { $0.0 == agent }?.1 ?? agent, symbol: "sparkles")
    }
    .pillMenu()
    .help("Choose the agent")
  }
  var modelMenu: some View {
    @Bindable var session = session
    let agent = session.agent
    let modelName = session.modelName
    let models = model.modelCatalog[agent] ?? []
    return Menu {
      Picker("Model", selection: $session.modelName) {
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
    do { try await model.loadModels(session.agent, reload: reload) } catch {
      catalogError = error.localizedDescription
    }
  }

  private var chatContext: [String: Any] {
    var context: [String: Any] = [:]
    if let course = model.course { context["classId"] = course }
    if let homework = model.review.session?.homework {
      context["classId"] = homework.classId
      context["homeworkId"] = homework.id
      if let row = model.review.current { context["studentId"] = row.id }
    }
    if let plan = session.plan { context["exportDraft"] = plan }
    return context
  }

  func sendChat(_ text: String) async throws {
    guard let client = model.client else { throw GraderError("Start the service.") }
    let session = session
    guard !session.streaming else { return }
    let files = session.attachments
    var message = ChatEntry(role: "user", text: text)
    message.fileNames = files.map(\.name)
    session.messages.append(message)
    session.attachments = []
    try session.save()
    let payload: [String: Any] = [
      "agent": session.agent, "model": session.modelName, "nativeExports": true,
      "attachments": files.map(\.payload),
      "messages": session.messages.map { ["role": $0.role, "text": $0.transcriptText] }
        .filter { $0["text"] != "" },
      "context": String(data: try JSONSerialization.data(withJSONObject: chatContext), encoding: .utf8) ?? ""
    ]
    let body = try JSONSerialization.data(withJSONObject: payload, options: .withoutEscapingSlashes)
    let index = session.messages.count
    session.messages.append(ChatEntry(role: "assistant", text: ""))
    session.streaming = true
    defer {
      session.finishReply(at: index)
      if model.assistant === session {
        do { try session.save() } catch { self.error = error.localizedDescription }
      }
    }
    var shown: [[String: Any]] = []
    try await client.chat(body: body, generation: model.generation) { event in
      await MainActor.run {
        if event.type == "marks", let text = event.text,
          let table = (try? JSONSerialization.jsonObject(with: Data(text.utf8))) as? [String: Any] {
          shown.append(table)
        } else {
          session.messages[index].receive(event)
        }
      }
    }
    for item in shown {
      guard model.assistant === session, let selection = item["plan"] as? [String: Any] else { continue }
      let table = try await marksTable(title: item["title"] as? String ?? "", plan: selection)
      session.messages[index].tables.append(table)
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

private struct ChatFilePicker: View {
  let picked: (Result<[URL], Error>) -> Void
  @State private var choosing = false

  var body: some View {
    Button { choosing = true } label: {
      Label("Add Local File", systemImage: "paperclip")
        .labelStyle(.iconOnly).frame(width: 28, height: 28)
        .background(.primary.opacity(0.07), in: Circle())
    }
    .buttonStyle(.plain)
    .help("Add Local File")
    .fileImporter(
      isPresented: $choosing, allowedContentTypes: [.data], allowsMultipleSelection: true, onCompletion: picked)
  }
}
