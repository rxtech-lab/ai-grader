import Foundation

final class LocalRequests: NSObject, URLSessionTaskDelegate {
  func urlSession(
    _ session: URLSession, task: URLSessionTask,
    willPerformHTTPRedirection response: HTTPURLResponse,
    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void
  ) { completionHandler(nil) }
}

package struct DatabaseState: Decodable {
  package let state, generation: String
  package let active, error, detected, gradebookId: String?
  package let unlocked: Bool
  package let profiles: [String]?
}
package struct Empty: Codable { package init() {} }
package struct Reply: Decodable { package let action: String }
package struct ServiceFailure: LocalizedError {
  package let status: Int
  package let errorDescription: String?
}

package actor Client {
  private let origin: URL
  private let secret: String
  private var sessionID = ""
  private let connection: URLSession
  private let stream: URLSession

  package init(origin: URL, secret: String) {
    self.origin = origin
    self.secret = secret
    let config = URLSessionConfiguration.ephemeral
    config.httpShouldSetCookies = false
    config.connectionProxyDictionary = [:]
    config.requestCachePolicy = .reloadIgnoringLocalCacheData
    config.timeoutIntervalForRequest = 30
    connection = URLSession(configuration: config, delegate: LocalRequests(), delegateQueue: nil)
    config.timeoutIntervalForRequest = 90  // service heartbeat every 25s
    config.timeoutIntervalForResource = .greatestFiniteMagnitude
    stream = URLSession(configuration: config, delegate: LocalRequests(), delegateQueue: nil)
  }

  package func close() {
    connection.invalidateAndCancel()
    stream.invalidateAndCancel()
  }
  package func connect() async throws {
    let result: [String: String] = try await send("/api/passkey/session", body: ["desktop": secret])
    guard let id = result["session"], !id.isEmpty else {
      throw GraderError("Missing desktop session.")
    }
    sessionID = id
  }
  private func request(
    _ path: String, method: String, generation: String, body: Data?, confirmation: String? = nil
  ) throws -> URLRequest {
    guard path.hasPrefix("/api/"), let url = URL(string: origin.absoluteString + path) else {
      throw GraderError("Invalid service route.")
    }
    var req = URLRequest(url: url)
    req.httpMethod = method
    req.httpBody = body
    req.setValue(origin.absoluteString, forHTTPHeaderField: "Origin")
    req.setValue("application/json", forHTTPHeaderField: "Content-Type")
    req.setValue(sessionID, forHTTPHeaderField: "X-Grader-Session")
    req.setValue(generation, forHTTPHeaderField: "X-Grader-Generation")
    req.setValue(confirmation, forHTTPHeaderField: "X-Grader-Delete-Token")
    return req
  }
  private func checked(_ data: Data, _ response: URLResponse) throws -> Data {
    guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
      let detail =
        (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
        // The diagnostic excerpt may cut through a UTF-8 sequence.
        // swiftlint:disable:next optional_data_string_conversion
        ?? String(decoding: data.prefix(512), as: UTF8.self)
      throw ServiceFailure(
        status: (response as? HTTPURLResponse)?.statusCode ?? 0,
        errorDescription: detail.isEmpty
          ? "The grading service could not complete the request." : detail)
    }
    return data
  }
  package func bytes(
    _ path: String, generation: String = "", method: String = "GET", body: Data? = nil,
    confirmation: String? = nil, timeout: TimeInterval? = nil
  ) async throws -> Data {
    var req = try request(
      path, method: method, generation: generation, body: body, confirmation: confirmation)
    if let timeout { req.timeoutInterval = timeout }
    let (data, response) = try await connection.data(for: req)
    return try checked(data, response)
  }
  package func get<T: Decodable>(_ path: String, generation: String = "") async throws -> T {
    try JSONDecoder().decode(T.self, from: await bytes(path, generation: generation))
  }
  package func send<T: Decodable, B: Encodable>(
    _ path: String, method: String = "POST", generation: String = "", body: B
  ) async throws -> T {
    let data = try await bytes(
      path, generation: generation, method: method, body: JSONEncoder().encode(body))
    return try JSONDecoder().decode(T.self, from: data)
  }
  package func unlock(open: @Sendable (URL) async -> Bool) async throws {
    let address: [String: String] = try await send("/api/passkey/handoff", body: Empty())
    do {
      let url = try LaunchProtocol.handoff(address["url"] ?? "", origin: origin)
      try Task.checkCancellation()
      guard await open(url) else { throw GraderError("Could not open the system browser.") }
      let deadline = ContinuousClock.now + .seconds(180)
      while ContinuousClock.now < deadline {
        try Task.checkCancellation()
        let result: Reply = try await send("/api/passkey/complete", body: Empty())
        if result.action == "unlocked" { return }
        try await Task.sleep(for: .milliseconds(400))
      }
      throw GraderError("Browser unlock expired.")
    } catch {
      // A cancelled request task cannot issue its own cleanup request.
      await Task { let _: Reply? = try? await self.send("/api/passkey/cancel", body: Empty()) }
        .value
      throw error
    }
  }
  package func canRelaunch() async throws -> Bool {
    var req = try request(
      "/api/desktop/prepare-relaunch", method: "POST", generation: "", body: nil)
    req.setValue(secret, forHTTPHeaderField: "X-Grader-Desktop")
    let (data, response) = try await connection.data(for: req)
    return try JSONDecoder().decode([String: Bool].self, from: checked(data, response))["ready"]
      == true
  }
  private func checkStream(_ bytes: URLSession.AsyncBytes, _ response: URLResponse) async throws {
    if let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) { return }
    var body = Data()
    for try await byte in bytes {
      body.append(byte)
      if body.count == 8192 { break }
    }
    _ = try checked(body, response)
  }
  package func chat(body: Data, generation: String, consume: (ChatEvent) async -> Void)
    async throws {
    let (bytes, response) = try await stream.bytes(
      for: request("/api/chat", method: "POST", generation: generation, body: body))
    defer { bytes.task.cancel() }
    try await checkStream(bytes, response)
    for try await line in bytes.lines {
      let event = try JSONDecoder().decode(ChatEvent.self, from: Data(line.utf8))
      if event.type == "error" { throw GraderError(event.error ?? "Assistant unavailable.") }
      await consume(event)
    }
  }
  package func events(
    _ path: String, generation: String, consume: (String, Data) async throws -> Void
  ) async throws {
    let (bytes, response) = try await stream.bytes(
      for: request(path + "/events", method: "GET", generation: generation, body: nil))
    defer { bytes.task.cancel() }
    try await checkStream(bytes, response)
    var event = ""
    var lines: [String] = []
    var buffer = Data()
    for try await byte in bytes {
      guard byte == 10 else {
        buffer.append(byte)
        continue
      }
      try Task.checkCancellation()
      if buffer.last == 13 { buffer.removeLast() }
      // Event streams replace invalid UTF-8 with the replacement character.
      // swiftlint:disable:next optional_data_string_conversion
      let line = String(decoding: buffer, as: UTF8.self)
      buffer.removeAll(keepingCapacity: true)
      if line.isEmpty {
        if !lines.isEmpty { try await consume(event, Data(lines.joined(separator: "\n").utf8)) }
        event = ""
        lines = []
      } else if line.hasPrefix("event: ") {
        event = String(line.dropFirst(7))
      } else if line.hasPrefix("data: ") {
        lines.append(String(line.dropFirst(6)))
      }
    }
  }
}
