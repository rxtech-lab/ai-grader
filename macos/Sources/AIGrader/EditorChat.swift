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
      .safeAreaInset(edge: .top, spacing: 0) {
        HStack(spacing: 10) {
          Picker("Agent", selection: $agent) {
            Text("Codex").tag("codex")
            Text("Claude").tag("claude")
          }
          .pickerStyle(.segmented)
          .fixedSize()
          TextField("Model (optional)", text: $modelName)
            .textFieldStyle(.roundedBorder)
            .frame(maxWidth: 220)
          Spacer()
        }
        .padding(.horizontal, 16).padding(.vertical, 8)
        .background(.bar)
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
    HStack(alignment: .bottom, spacing: 10) {
      TextField("Message", text: $draft, axis: .vertical)
        .textFieldStyle(.plain)
        .lineLimit(1...6)
        .onSubmit { if !draft.isEmpty { work { try await sendChat() } } }
        .padding(.vertical, 6)
      Button {
        work { try await sendChat() }
      } label: {
        Label("Send", systemImage: "arrow.up").labelStyle(.iconOnly).fontWeight(.semibold)
      }
      .primaryButtonStyle()
      .buttonBorderShape(.circle)
      .disabled(draft.isEmpty)
    }
    .padding(.leading, 16).padding(.trailing, 6).padding(.vertical, 6)
    .glassSurface(cornerRadius: 22)
    .padding(16)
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
