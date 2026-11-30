import CryptoKit
import Foundation

package struct ServiceLaunchOptions: Codable, Equatable {
  package let address: String?
  package let directory: String?

  package init(arguments: [String]) {
    func value(_ name: String) -> String? {
      guard let index = arguments.firstIndex(of: name), arguments.indices.contains(index + 1) else {
        return nil
      }
      return arguments[index + 1]
    }
    address = value("--addr")
    directory = value("--data-dir").map { URL(fileURLWithPath: $0).standardizedFileURL.path }
  }

  var isCustom: Bool { address != nil || directory != nil }
}

// Sparkle relaunches the app without its original command-line arguments.
// Pass only the two launcher options to the same app copy and target build.
package struct UpdateLaunch {
  @MainActor
  package func prepare(
    _ options: ServiceLaunchOptions, for version: String, interval: Duration = .seconds(1),
    permitted: () async -> Bool
  ) async throws {
    while !(await permitted()) { try await Task.sleep(for: interval) }
    try Task.checkCancellation()
    try stage(options, for: version)
  }
  let file: URL

  package init(bundle: URL, temporaryDirectory: URL = FileManager.default.temporaryDirectory) {
    let path = bundle.standardizedFileURL.resolvingSymlinksInPath().path
    let identifier = SHA256.hash(data: Data(path.utf8)).map { String(format: "%02x", $0) }.joined()
    file = temporaryDirectory.appendingPathComponent(
      "io.rxlab.ai-grader-relaunch-\(identifier).json")
  }

  private struct Pending: Codable {
    let build: String
    let expires: Date
    let options: ServiceLaunchOptions
  }

  package func stage(_ options: ServiceLaunchOptions, for build: String, now: Date = Date()) throws {
    guard options.isCustom else {
      if FileManager.default.fileExists(atPath: file.path) {
        try FileManager.default.removeItem(at: file)
      }
      return
    }
    let pending = Pending(build: build, expires: now.addingTimeInterval(600), options: options)
    let data = try JSONEncoder().encode(pending)
    var template = Array((file.path + ".XXXXXX").utf8CString)
    let descriptor = mkstemp(&template)  // owner-only from the first write
    guard descriptor >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
    let path = String(cString: template)
    defer { unlink(path) }
    let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
    try handle.write(contentsOf: data)
    try handle.synchronize()
    try handle.close()
    guard rename(path, file.path) == 0 else {
      throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
    }
  }

  package func consume(for build: String, arguments: [String], now: Date = Date()) throws
    -> ServiceLaunchOptions {
    let explicit = ServiceLaunchOptions(arguments: arguments)
    let fileManager = FileManager.default
    guard fileManager.fileExists(atPath: file.path) else { return explicit }
    let pending: Pending
    do { pending = try JSONDecoder().decode(Pending.self, from: Data(contentsOf: file)) } catch let
      error as CocoaError where error.code == .fileReadNoSuchFile { return explicit } catch {
      try? fileManager.removeItem(at: file)
      if explicit.isCustom { return explicit }
      throw error
    }
    guard pending.expires > now else {
      try? fileManager.removeItem(at: file)
      return explicit
    }
    guard pending.build == build else { return explicit }
    do { try fileManager.removeItem(at: file) } catch let error as CocoaError
      where error.code == .fileNoSuchFile { return explicit }
    return explicit.isCustom ? explicit : pending.options
  }
}
