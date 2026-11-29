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
              String(parts[2]) == "http://localhost:\(port)" else {
            throw GraderError("Could not authenticate the local grading service.")
        }
        return url
    }
    package static func handoff(_ address: String, origin: URL) throws -> URL {
        let prefix = origin.absoluteString + "/passkey#"
        guard address.hasPrefix(prefix), address.dropFirst(prefix.count).range(of: #"^[A-Za-z0-9_-]{20,128}$"#, options: .regularExpression) != nil,
              let url = URL(string: address) else { throw GraderError("Invalid browser passkey address.") }
        return url
    }
}

@MainActor
package final class Service {
    private let child = Process()
    private let lifetime = Pipe()
    private var stopped = false
    package init() {}

    package func start(executable: URL, options: ServiceLaunchOptions, onExit: @escaping (Int32) -> Void) async throws -> Client {
        let token = UUID().uuidString + UUID().uuidString
        var environment = ProcessInfo.processInfo.environment
        var paths = (environment["PATH"] ?? "/usr/bin:/bin").components(separatedBy: ":")
        for path in ["/opt/homebrew/bin", "/usr/local/bin", "/Applications/Docker.app/Contents/Resources/bin",
                     FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".local/bin").path] where !paths.contains(path) {
            paths.append(path)
        }
        environment["PATH"] = paths.joined(separator: ":")
        environment["GRADER_DESKTOP_LAUNCH_TOKEN"] = token
        let fm = FileManager.default
        let support = try options.directory.map { URL(fileURLWithPath: $0) } ?? fm.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true).appendingPathComponent("AI Grader")
        if fm.currentDirectoryPath == "/" {
            let workspace = support.appendingPathComponent("Desktop Workspace")
            try fm.createDirectory(at: workspace, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            child.currentDirectoryURL = workspace
        }
        let output = Pipe()
        child.executableURL = executable
        child.arguments = ["--no-open", "--addr", options.address ?? "127.0.0.1:0", "--data-dir", support.path]
        child.environment = environment
        child.standardInput = lifetime
        child.standardOutput = output
        child.terminationHandler = { [weak self] child in
            Task { @MainActor in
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
        let line = try await Task.detached {
            var data = Data()
            let input = output.fileHandleForReading
            defer { try? input.close() }
            while data.count < 4096, let part = try input.read(upToCount: 1), let byte = part.first {
                if byte == 10 { return String(decoding: data, as: UTF8.self) }
                data.append(byte)
            }
            throw GraderError("The grading service exited or timed out before announcing its address.")
        }.value
        try Task.checkCancellation()
        let client = try Client(origin: LaunchProtocol.origin(line, token: token), secret: token)
        try await client.connect()
        return client
    }

    package func stop() {
        stopped = true
        try? lifetime.fileHandleForWriting.close()
        if child.isRunning { child.terminate(); child.waitUntilExit() }
    }
}
