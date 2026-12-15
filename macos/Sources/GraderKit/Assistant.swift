import CryptoKit
import Foundation
import Observation

package struct ChatEvent: Decodable {
  package let type: String
  package let text, itemId, status, error: String?
}

package struct ToolCall: Codable, Identifiable, Equatable {
  package enum Status: String, Codable { case running, succeeded, failed, interrupted }
  package let id: String
  package var label: String
  package var status: Status
  package var error: String?

  package var title: String {
    guard label.hasPrefix("Using ") else { return label }
    let name = label.dropFirst("Using ".count)
    return name.prefix(1).uppercased() + name.dropFirst()
  }
}

/// Keep the exact report and downloadable files together, even if grades change later.
package struct MarksTable: Identifiable, Codable {
  package let id: UUID
  package let title: String
  private let selection: Data
  package let report: MarksReport
  package let files: [String: Data]

  /// Worksheets laid out as exported. Empty for chats saved before workbooks.
  package var sheets: [MarksGrid] { report.sheets ?? [] }

  package var plan: [String: Any] {
    (try? JSONSerialization.jsonObject(with: selection)) as? [String: Any] ?? [:]
  }

  private struct Response: Decodable {
    let report: MarksReport
    let files: [String: Data]
  }

  package init(title: String, plan: [String: Any], data: Data) throws {
    let response = try JSONDecoder().decode(Response.self, from: data)
    id = UUID()
    self.title = title.isEmpty ? "Student marks" : title
    selection = try JSONSerialization.data(withJSONObject: plan)
    report = response.report
    files = response.files
  }
}

/// Only the display names go into history. File bytes belong to one message.
package struct ChatAttachment: Identifiable, Sendable {
  package let id = UUID()
  package let name: String
  package let data: Data

  package static func adding(_ urls: [URL], to existing: [Self]) async throws -> [Self] {
    guard existing.count + urls.count <= 10 else { throw GraderError("Attach up to 10 files per message.") }
    var result = existing
    var remaining = 4 * 1024 * 1024 - existing.reduce(0) { $0 + $1.data.count }
    for url in urls {
      let scoped = url.startAccessingSecurityScopedResource()
      defer { if scoped { url.stopAccessingSecurityScopedResource() } }
      let values = try url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
      guard values.isRegularFile == true else { throw GraderError("Choose a regular file.") }
      guard let size = values.fileSize, size <= remaining else {
        throw GraderError("Attachments must total at most 4 MiB per message.")
      }
      let handle = try FileHandle(forReadingFrom: url)
      defer { try? handle.close() }
      guard let data = try handle.read(upToCount: remaining + 1), !data.isEmpty, data.count == size else {
        throw GraderError("The file is empty or changed while reading. Choose it again.")
      }
      remaining -= data.count
      result.append(Self(name: url.lastPathComponent, data: data))
    }
    return result
  }

  package var payload: [String: String] { ["name": name, "data": data.base64EncodedString()] }
}

package struct ChatEntry: Identifiable, Codable {
  package let id: UUID
  package let role: String
  package var text: String
  package var fileNames: [String]?
  package var tables: [MarksTable]
  package var tools: [ToolCall] = []

  package init(role: String, text: String, tables: [MarksTable] = []) {
    id = UUID()
    self.role = role
    self.text = text
    self.tables = tables
  }

  // Keep tool outcomes in follow-up turns, including older saved chats that
  // recorded the failure but did not retain the reason.
  package var transcriptText: String {
    guard role == "assistant" else { return text }
    let failures = tools.filter { $0.status == .failed }.map { call in
      "\(call.title) failed. \(call.error ?? "The reason was not recorded.")"
    }
    return ([text] + failures).filter { !$0.isEmpty }.joined(separator: "\n")
  }

  package mutating func receive(_ event: ChatEvent) {
    switch event.type {
    case "delta": text += event.text ?? ""
    case "done": text = event.text ?? text
    case "tool":
      let status = ToolCall.Status(rawValue: event.status ?? "") ?? .running
      let label = event.text ?? ""
      let reason = status == .failed ? event.error.map { String($0.prefix(500)) } : nil
      let index = tools.firstIndex { call in
        if let id = event.itemId, !id.isEmpty { return call.id == id }
        return status != .running && call.status == .running && call.label == label
      }
      if let index {
        tools[index].status = status
        tools[index].error = reason
        if !label.isEmpty { tools[index].label = label }
      } else {
        let key = event.itemId ?? ""
        tools.append(ToolCall(id: key.isEmpty ? UUID().uuidString : key,
                              label: label.isEmpty ? "Tool call" : label, status: status, error: reason))
      }
    default: break
    }
  }

  package mutating func finish() {
    for index in tools.indices where tools[index].status == .running {
      tools[index].status = .interrupted
    }
  }
}

/// The workspace owns the live stream, so closing its window doesn't lose a reply.
@MainActor @Observable
package final class AssistantSession {
  private struct Conversation: Codable {
    var messages: [ChatEntry] = []
    var agent = "codex"
    var modelName = ""
  }

  private var conversation = Conversation()
  private var file: URL?
  package var streaming = false
  package var draft = ""
  package var attachments: [ChatAttachment] = []
  package var messages: [ChatEntry] {
    get { conversation.messages }
    _modify { yield &conversation.messages }
  }
  package var agent: String {
    get { conversation.agent }
    set {
      if newValue != agent { conversation.modelName = "" }
      conversation.agent = newValue
    }
  }
  package var modelName: String {
    get { conversation.modelName }
    set { conversation.modelName = newValue }
  }
  package var plan: [String: Any]? {
    messages.reversed().lazy.compactMap { $0.tables.last }.first?.plan
  }

  package init() {}

  package func restore(book: String, support: URL) throws {
    guard file == nil, !book.isEmpty else { return }
    let key = SHA256.hash(data: Data(book.utf8)).map { String(format: "%02x", $0) }.joined()
    let directory = support.appendingPathComponent("Assistant")
    let url = directory.appendingPathComponent(key + ".plist")
    try FileManager.default.createDirectory(
      at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
    if FileManager.default.fileExists(atPath: url.path) {
      conversation = try PropertyListDecoder().decode(Conversation.self, from: Data(contentsOf: url))
    }
    file = url
  }

  package func save() throws {
    guard let file else { return }
    try PropertyListEncoder().encode(conversation).write(to: file, options: .atomic)
  }

  package func finishReply(at index: Int) {
    streaming = false
    messages[index].finish()
    let reply = messages[index]
    if reply.text.isEmpty && reply.tables.isEmpty && reply.tools.isEmpty {
      messages.remove(at: index)
    }
  }

  package func newChat() throws {
    guard !streaming else { return }
    if let file, FileManager.default.fileExists(atPath: file.path) {
      try FileManager.default.removeItem(at: file)
    }
    messages = []
    draft = ""
    attachments = []
  }
}
