import Foundation

package struct GraderError: LocalizedError {
  package let errorDescription: String?
  package init(_ message: String) { errorDescription = message }
}

package enum LaunchProtocol {
  package static func origin(_ line: String, token: String) throws -> URL {
    let parts = line.split(separator: " ", omittingEmptySubsequences: false)
    guard parts.count == 3, parts[0] == "GRADER_DESKTOP", parts[1] == Substring(token),
      let url = URL(string: String(parts[2])), let port = url.port, (1...65535).contains(port),
      String(parts[2]) == "http://localhost:\(port)"
    else {
      throw GraderError("Could not authenticate the local grading service.")
    }
    return url
  }
  package static func handoff(_ address: String, origin: URL) throws -> URL {
    let prefix = origin.absoluteString + "/passkey#"
    guard address.hasPrefix(prefix),
      address.dropFirst(prefix.count).range(
        of: #"^[A-Za-z0-9_-]{20,128}$"#, options: .regularExpression) != nil,
      let url = URL(string: address)
    else { throw GraderError("Invalid browser passkey address.") }
    return url
  }
}

/// Keeps the last few kilobytes the service wrote to stderr, so a failed launch
/// can report the service's own reason instead of a generic timeout.
final class ErrorTail: @unchecked Sendable {
  private let lock = NSLock()
  private var data = Data()
  func append(_ chunk: Data) {
    lock.lock()
    defer { lock.unlock() }
    data.append(chunk)
    if data.count > 4096 { data = data.suffix(4096) }
  }
  var lastLine: String? {
    lock.lock()
    defer { lock.unlock() }
    let text = String(bytes: data, encoding: .utf8) ?? ""
    return text.split(whereSeparator: \.isNewline).last.map {
      $0.trimmingCharacters(in: .whitespaces)
    }.flatMap { $0.isEmpty ? nil : $0 }
  }
}

@MainActor
package final class Service {
  private let child = Process()
  private let lifetime = Pipe()
  private var stopped = false
  private let tail = ErrorTail()
  /// The last line the service wrote to stderr, usually the reason it exited.
  package var failureReason: String? { tail.lastLine }
  package init() {}

  package func start(
    executable: URL, options: ServiceLaunchOptions, onExit: @escaping (Int32) -> Void
  ) async throws -> Client {
    let token = UUID().uuidString + UUID().uuidString
    let support = try prepareWorkingDirectory(options: options)
    let output = Pipe()
    let errors = captureErrors()
    child.executableURL = executable
    child.arguments = [
      "--no-open", "--addr", options.address ?? "127.0.0.1:0", "--data-dir", support.path
    ]
    child.environment = launchEnvironment(token: token)
    child.standardInput = lifetime
    child.standardOutput = output
    child.standardError = errors
    child.terminationHandler = { [weak self] child in
      Task { @MainActor in
        // Let the stderr reader collect the service's final message first.
        try? await Task.sleep(for: .milliseconds(200))
        guard let self, !self.stopped else { return }
        onExit(child.terminationStatus)
      }
    }
    try child.run()
    try lifetime.fileHandleForReading.close()
    let timeout = Task {
      try await Task.sleep(for: .seconds(15))
      if child.isRunning { stop() }
    }
    defer { timeout.cancel() }
    let announced = try? await Task.detached {
      var data = Data()
      let input = output.fileHandleForReading
      defer { try? input.close() }
      while data.count < 4096, let part = try input.read(upToCount: 1), let byte = part.first {
        if byte == 10 { return String(bytes: data, encoding: .utf8) }
        data.append(byte)
      }
      throw GraderError("The grading service exited or timed out before announcing its address.")
    }.value
    guard let line = announced else {
      // Give the stderr reader a moment to collect the service's final message.
      try? await Task.sleep(for: .milliseconds(200))
      throw GraderError(
        tail.lastLine.map { "The grading service could not start: \($0)." }
          ?? "The grading service exited or timed out before announcing its address.")
    }
    try Task.checkCancellation()
    let client = try Client(origin: LaunchProtocol.origin(line, token: token), secret: token)
    try await client.connect()
    return client
  }

  private func launchEnvironment(token: String) -> [String: String] {
    var environment = ProcessInfo.processInfo.environment
    var paths = (environment["PATH"] ?? "/usr/bin:/bin").components(separatedBy: ":")
    for path in [
      "/opt/homebrew/bin", "/usr/local/bin", "/Applications/Docker.app/Contents/Resources/bin",
      FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".local/bin").path
    ] where !paths.contains(path) {
      paths.append(path)
    }
    environment["PATH"] = paths.joined(separator: ":")
    environment["GRADER_DESKTOP_LAUNCH_TOKEN"] = token
    return environment
  }

  private func prepareWorkingDirectory(options: ServiceLaunchOptions) throws -> URL {
    let fileManager = FileManager.default
    let support =
      try options.directory.map { URL(fileURLWithPath: $0) }
      ?? fileManager.url(
        for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true
      ).appendingPathComponent("AI Grader")
    if fileManager.currentDirectoryPath == "/" {
      let workspace = support.appendingPathComponent("Desktop Workspace")
      try fileManager.createDirectory(
        at: workspace, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
      child.currentDirectoryURL = workspace
    }
    return support
  }

  private func captureErrors() -> Pipe {
    let errors = Pipe()
    let tail = tail
    errors.fileHandleForReading.readabilityHandler = { handle in
      let chunk = handle.availableData
      if chunk.isEmpty {
        handle.readabilityHandler = nil
        return
      }
      tail.append(chunk)
      FileHandle.standardError.write(chunk)
    }
    return errors
  }

  package func stop() {
    stopped = true
    try? lifetime.fileHandleForWriting.close()
    if child.isRunning {
      child.terminate()
      child.waitUntilExit()
    }
  }
}
