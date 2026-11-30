import XCTest

@testable import GraderKit

final class UpdateLaunchTests: XCTestCase {
  func testPreservesOptionsOnlyForIntendedBuild() throws {

    let fileManager = FileManager.default
    let dir = fileManager.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
    try fileManager.createDirectory(
      at: dir, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
    defer { try? fileManager.removeItem(at: dir) }
    let source = ServiceLaunchOptions(arguments: [
      "--addr", "127.0.0.1:4567", "--data-dir", "./custom-support", "--other", "discarded"
    ])
    let empty = ServiceLaunchOptions(arguments: [])
    let other = ServiceLaunchOptions(arguments: ["--addr", "localhost:6000"])
    let ticket = UpdateLaunch(
      bundle: dir.appendingPathComponent("Grader.app"), temporaryDirectory: dir)
    let secondCopy = UpdateLaunch(
      bundle: dir.appendingPathComponent("Other Grader.app"), temporaryDirectory: dir)
    let now = Date()
    func expect(_ condition: Bool, _ message: String) {
      if !condition { fatalError(message) }
    }
    try ticket.stage(source, for: "73", now: now)
    expect(
      source.directory?.hasPrefix("/") == true, "relative data directory was not resolved at launch"
    )
    let attributes = try fileManager.attributesOfItem(atPath: ticket.file.path)
    expect(attributes[.posixPermissions] as? Int == 0o600, "update settings were not owner-only")
    expect(
      try secondCopy.consume(for: "73", arguments: []) == empty, "another app consumed the settings"
    )
    expect(
      try ticket.consume(for: "72", arguments: []) == empty, "an old build consumed the settings")
    expect(try ticket.consume(for: "73", arguments: []) == source, "upgrade lost the service flags")
    expect(
      try ticket.consume(for: "73", arguments: []) == empty,
      "a subsequent launch replayed the settings")
    try ticket.stage(source, for: "74", now: now)
    expect(
      try ticket.consume(for: "74", arguments: ["--addr", "localhost:6000"]) == other,
      "explicit settings did not win")
    try ticket.stage(source, for: "75", now: now)
    expect(
      try ticket.consume(for: "75", arguments: [], now: now.addingTimeInterval(601)) == empty,
      "expired settings were accepted")
    try ticket.stage(empty, for: "76")
    expect(!fileManager.fileExists(atPath: ticket.file.path), "default launch wrote unnecessary state")
  }
}
