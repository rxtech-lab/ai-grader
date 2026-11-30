import AppKit
import GraderKit
import SwiftUI

extension EditorView {
  // MARK: Assistant chat

  var chat: some View {
    VStack(spacing: 0) {
      ScrollViewReader { proxy in
        ScrollView {
          LazyVStack(alignment: .leading, spacing: 12) {
            if messages.isEmpty {
              ContentUnavailableView(
                editor == .exportChat ? "Describe a Report" : "Ask the Assistant",
                systemImage: editor == .exportChat ? "tablecells" : "sparkles",
                description: Text(
                  editor == .exportChat
                    ? "Tell the assistant which classes, homework, and columns to export."
                    : "Ask about the open homework, rubric, or grades.")
              )
              .padding(.top, 60)
            }
            ForEach(messages.indices, id: \.self) { index in
              bubble(messages[index]).id(index)
            }
            if editor == .exportChat && !entries.isEmpty { savedExports }
          }
          .padding(20)
        }
        .onChange(of: messages.count) { _, count in
          withAnimation { proxy.scrollTo(count - 1, anchor: .bottom) }
        }
      }
      if !error.isEmpty { FormError(message: error).padding(.horizontal, 16).padding(.top, 8) }
      if editor == .exportChat, plan != nil { planBar }
      composer
    }
  }
  func bubble(_ entry: [String: String]) -> some View {
    let user = entry["role"] == "user"
    let text = entry["text"] ?? ""
    return HStack {
      if user { Spacer(minLength: 60) }
      Group {
        if text.isEmpty {
          ProgressView().controlSize(.small).padding(4)
        } else {
          let options = AttributedString.MarkdownParsingOptions(
            interpretedSyntax: .inlineOnlyPreservingWhitespace)
          Text((try? AttributedString(markdown: text, options: options)) ?? AttributedString(text))
            .textSelection(.enabled)
        }
      }
      .padding(.horizontal, 14).padding(.vertical, 9)
      .foregroundStyle(user ? Color.white : Color.primary)
      .background(
        user ? AnyShapeStyle(Color.accentColor.gradient) : AnyShapeStyle(.quaternary),
        in: RoundedRectangle(cornerRadius: 18, style: .continuous))
      if !user { Spacer(minLength: 60) }
    }
  }
  var savedExports: some View {
    VStack(alignment: .leading, spacing: 8) {
      Text("Saved Exports").font(.headline)
      ForEach(entries.indices, id: \.self) { index in
        Button(entries[index]["name"] as? String ?? "Saved export", systemImage: "tablecells") {
          plan = entries[index]["plan"] as? [String: Any]
        }
        .secondaryButtonStyle()
      }
    }
    .padding(.top, 8)
  }
  var planBar: some View {
    HStack(spacing: 8) {
      TextField("Export name", text: $name).textFieldStyle(.roundedBorder).frame(maxWidth: 200)
      Button("Save Export") {
        work {
          try await model.action("/api/export/saved", values: ["name": name, "plan": plan ?? [:]])
          try await load()
        }
      }
      Spacer()
      Button("Preview Report…") {
        work {
          let report = try await json("/api/export/report", ["plan": plan ?? [:]])
          reportPreview = NativeReport(rows: report["rows"] as? [[String: Any]] ?? [])
        }
      }
      Button("Export Report…") {
        work {
          if let url = await choosePath(save: true, name: "Report.xlsx") {
            try await model.action(
              "/api/export/write", values: ["path": url.path, "overwrite": true, "plan": plan ?? [:]])
          }
        }
      }
      .primaryButtonStyle()
    }
    .padding(.horizontal, 16).padding(.top, 10)
  }
  var composer: some View {
    VStack(alignment: .leading, spacing: 8) {
      TextField("Message", text: $draft, axis: .vertical)
        .textFieldStyle(.plain)
        .lineLimit(1...8)
        .onSubmit { if !draft.isEmpty { work { try await sendChat() } } }
        .padding(.horizontal, 6).padding(.top, 4)
      HStack(spacing: 4) {
        agentMenu
        modelMenu
        Spacer()
        Button {
          work { try await sendChat() }
        } label: {
          Label("Send", systemImage: "arrow.up").labelStyle(.iconOnly).fontWeight(.semibold)
        }
        .primaryButtonStyle()
        .buttonBorderShape(.circle)
        .disabled(draft.isEmpty || busy)
      }
    }
    .padding(10)
    .glassSurface(cornerRadius: 20)
    .padding(16)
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
      Text(Self.agents.first { $0.0 == agent }?.1 ?? agent)
    }
    .menuStyle(.borderlessButton)
    .fixedSize()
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
      Text(models.label(for: modelName))
    }
    .menuStyle(.borderlessButton)
    .fixedSize()
    .help(catalogError.isEmpty ? "Choose the model" : catalogError)
    .task(id: agent) { await loadCatalog() }
  }
  func loadCatalog(reload: Bool = false) async {
    catalogError = ""
    do { try await model.loadModels(agent, reload: reload) } catch {
      catalogError = error.localizedDescription
    }
  }

  func sendChat() async throws {
    messages.append(["role": "user", "text": draft])
    draft = ""
    var payload: [String: Any] = ["agent": agent, "model": modelName, "messages": messages]
    if editor == .exportChat {
      if let plan { payload["draft"] = plan }
      let response = try await json("/api/export/chat", payload)
      plan = response["plan"] as? [String: Any] ?? plan
      messages.append(["role": "assistant", "text": response["message"] as? String ?? ""])
    } else {
      payload["context"] = model.review.session?.homework.name ?? ""
      guard let client = model.client else { return }
      messages.append(["role": "assistant", "text": ""])
      try await client.chat(
        body: JSONSerialization.data(withJSONObject: payload), generation: model.generation
      ) { type, text in
        await MainActor.run {
          if type == "done" { messages[messages.count - 1]["text"] = text }
          if type == "delta" { messages[messages.count - 1]["text", default: ""] += text }
        }
      }
    }
  }
}
