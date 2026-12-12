import Foundation

/// Keep a registry port separate from a tag, and preserve pinned references.
package struct ImageReference: Equatable {
  package static let official = "ghcr.io/rxtech-lab/ai-grader/runner"
  package let name: String
  package let version: String

  package init(_ input: String) {
    let text = input.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.hasPrefix("sha256:") {
      name = text
      version = ""
    } else if let separator = text.lastIndex(of: "@") {
      name = String(text[..<separator])
      version = String(text[text.index(after: separator)...])
    } else if let colon = text.lastIndex(of: ":"), !text[colon...].contains("/") {
      name = String(text[..<colon])
      version = String(text[text.index(after: colon)...])
    } else {
      name = text
      version = ""
    }
  }

  package func reference(_ tag: String) -> String {
    if tag.isEmpty { return name }
    return name + (tag.hasPrefix("sha256:") ? "@" : ":") + tag
  }
}

package struct ImageRegistry {
  private let root: URL
  private let repository: String
  private let session: URLSession
  private var token: String?

  package init(name: String) throws {
    let config = URLSessionConfiguration.ephemeral
    config.urlCredentialStorage = nil
    config.httpShouldSetCookies = false
    config.timeoutIntervalForRequest = 15
    config.timeoutIntervalForResource = 30
    try self.init(name: name, session: URLSession(configuration: config, delegate: LocalRequests(), delegateQueue: nil))
  }

  init(name: String, session: URLSession) throws {
    var parts = name.components(separatedBy: "/")
    var host = "registry-1.docker.io"
    if parts.count > 1 && (parts[0].contains(".") || parts[0].contains(":") || parts[0] == "localhost") {
      host = parts.removeFirst().lowercased()
      if ["docker.io", "index.docker.io"].contains(host) { host = "registry-1.docker.io" }
    }
    if host == "registry-1.docker.io" && parts.count == 1 { parts.insert("library", at: 0) }
    repository = parts.joined(separator: "/")
    guard name.utf8.count <= 255,
      host.wholeMatch(of: #/[a-z0-9][a-z0-9.-]*(?::[0-9]{1,5})?/#) != nil,
      parts.allSatisfy({ $0.wholeMatch(of: #/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*/#) != nil }),
      let url = URL(string: "https://\(host)/v2/\(repository)/"), (url.port ?? 443) <= 65535
    else { throw GraderError("Enter a repository name, such as alpine or ghcr.io/owner/image.") }
    root = url
    self.session = session
  }

  package mutating func versions() async throws -> [String] {
    struct Page: Decodable { let tags: [String]? }
    var next = root.appending(path: "tags/list").appending(queryItems: [URLQueryItem(name: "n", value: "1000")])
    var tags = Set<String>()
    var visited = Set<URL>()
    while visited.insert(next).inserted {
      let (data, response) = try await request(next)
      let page = try JSONDecoder().decode(Page.self, from: data)
      tags.formUnion((page.tags ?? []).filter(Self.validTag))
      guard let link = response.value(forHTTPHeaderField: "Link"),
        let path = link.firstMatch(of: #/<([^>]+)>\s*;\s*rel="?next"?/#)?.1,
        let url = URL(string: String(path), relativeTo: next)?.absoluteURL,
        url.scheme == "https", url.host == root.host, url.port == root.port,
        url.user == nil, url.password == nil, url.path == next.path, visited.count < 20
      else { break }
      next = url
    }
    guard !tags.isEmpty else { throw GraderError("This image has no published versions.") }
    return Self.sorted(tags)
  }

  package static func sorted(_ tags: Set<String>) -> [String] {
    tags.sorted { left, right in
      if left == "latest" || right == "latest" { return right != "latest" }
      return left.compare(right, options: .numeric) == .orderedDescending
    }
  }

  private static func validTag(_ tag: String) -> Bool {
    tag.wholeMatch(of: #/[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}/#) != nil
  }

  /// Check the selected manifest without downloading the image layers.
  package mutating func verify(_ version: String) async throws {
    guard Self.validTag(version) || version.wholeMatch(of: #/sha256:[a-f0-9]{64}/#) != nil else {
      throw GraderError("Invalid image version.")
    }
    _ = try await request(root.appending(path: "manifests/\(version)"), manifest: true)
  }

  private mutating func request(_ url: URL, manifest: Bool = false) async throws -> (Data, HTTPURLResponse) {
    var request = URLRequest(url: url)
    if manifest {
      request.httpMethod = "HEAD"
      let types = [
        "application/vnd.oci.image.index.v1+json", "application/vnd.oci.image.manifest.v1+json",
        "application/vnd.docker.distribution.manifest.list.v2+json",
        "application/vnd.docker.distribution.manifest.v2+json"
      ]
      request.setValue(types.joined(separator: ", "), forHTTPHeaderField: "Accept")
    }
    for attempt in 0...1 {
      if let token { request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization") }
      let (data, response) = try await session.data(for: request)
      guard let http = response as? HTTPURLResponse else { throw URLError(.badServerResponse) }
      if http.statusCode == 200 { return (data, http) }
      if http.statusCode == 401, attempt == 0, let challenge = http.value(forHTTPHeaderField: "WWW-Authenticate") {
        token = try await anonymousToken(challenge)
        continue
      }
      switch http.statusCode {
      case 401, 403: throw GraderError("Image unavailable or private. Check the name or use a local image.")
      case 404: throw GraderError(manifest ? "This image version does not exist." : "Image not found.")
      case 429: throw GraderError("Registry rate limit reached. Try again later.")
      default: throw GraderError("Registry lookup failed (HTTP \(http.statusCode)).")
      }
    }
    throw URLError(.userAuthenticationRequired)
  }

  private func anonymousToken(_ challenge: String) async throws -> String {
    struct Reply: Decodable {
      let token: String?
      let accessToken: String?
    }
    guard challenge.lowercased().hasPrefix("bearer "),
      let realm = challenge.firstMatch(of: #/realm="([^"]+)"/#)?.1,
      let url = URL(string: String(realm)), url.scheme == "https", url.user == nil, url.password == nil,
      (url.host == root.host && url.port == root.port)
        || (root.host == "registry-1.docker.io" && url.host == "auth.docker.io")
    else { throw GraderError("Registry requires sign-in. Pull the image locally first.") }
    var query = [URLQueryItem(name: "scope", value: "repository:\(repository):pull")]
    if let service = challenge.firstMatch(of: #/service="([^"]+)"/#)?.1 {
      query.append(URLQueryItem(name: "service", value: String(service)))
    }
    let (data, response) = try await session.data(from: url.appending(queryItems: query))
    let decoder = JSONDecoder()
    decoder.keyDecodingStrategy = .convertFromSnakeCase
    guard (response as? HTTPURLResponse)?.statusCode == 200,
      let reply = try? decoder.decode(Reply.self, from: data),
      let value = reply.token ?? reply.accessToken, !value.isEmpty
    else { throw GraderError("Image unavailable or private. Check the name or use a local image.") }
    return value
  }
}
