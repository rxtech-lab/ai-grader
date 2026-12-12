import XCTest
@testable import GraderKit

final class ImageRegistryTests: XCTestCase {
  func testNamesAndVersions() throws {
    let image = ImageReference(" example.org:5000/org/runner:v2.4 ")
    XCTAssertEqual(image.name, "example.org:5000/org/runner")
    XCTAssertEqual(image.version, "v2.4")
    XCTAssertEqual(image.reference("v3"), "example.org:5000/org/runner:v3")
    XCTAssertEqual(ImageReference("localhost:5000/dev").version, "")
    XCTAssertEqual(ImageReference("alpine").reference("latest"), "alpine:latest")
    XCTAssertEqual(ImageReference("image@sha256:abcd").reference("sha256:abcd"), "image@sha256:abcd")
    XCTAssertEqual(ImageReference("ai-grader-runner:local").version, "local")
    for input in ["", "../unsafe", "repo//name", "https://registry.io/image", "bad?x", "user@host/image"] {
      XCTAssertThrowsError(try ImageRegistry(name: input))
    }
  }

  func testRegistryLookupAndVerification() async throws {
    let config = URLSessionConfiguration.ephemeral
    config.protocolClasses = [RegistryStub.self]
    let session = URLSession(configuration: config)
    defer { session.invalidateAndCancel() }
    var registry = try ImageRegistry(name: "alpine", session: session)
    let versions = try await registry.versions()
    XCTAssertEqual(versions, ["latest", "3.10", "3.9"])
    try await registry.verify("3.10")
    do {
      try await registry.verify("missing")
      XCTFail("Missing tag passed verification")
    } catch { XCTAssertTrue(error.localizedDescription.contains("does not exist")) }
    var missing = try ImageRegistry(name: "invalid", session: session)
    do {
      _ = try await missing.versions()
      XCTFail("Missing repository returned tags")
    } catch { XCTAssertTrue(error.localizedDescription.contains("not found")) }
  }
}

private class RegistryStub: URLProtocol {
  override class func canInit(with request: URLRequest) -> Bool { true }
  override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
  override func stopLoading() {}
  override func startLoading() {
    guard let url = request.url else { return }
    func respond(_ status: Int, _ text: String, _ fields: [String: String] = [:]) {
      guard let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: nil, headerFields: fields)
      else { return }
      client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
      client?.urlProtocol(self, didLoad: Data(text.utf8))
      client?.urlProtocolDidFinishLoading(self)
    }
    if url.host == "auth.docker.io" {
      XCTAssertTrue(url.query?.contains("library/alpine") == true)
      respond(200, #"{"access_token":"testing"}"#)
      return
    }
    XCTAssertEqual(url.host, "registry-1.docker.io")
    switch url.path {
    case "/v2/library/alpine/tags/list":
      if request.value(forHTTPHeaderField: "Authorization") == nil {
        respond(401, "", ["WWW-Authenticate": #"Bearer realm="https://auth.docker.io/token",service="docker.io""#])
      } else if url.query?.contains("last=") == true {
        respond(200, #"{"tags":["latest","3.9"]}"#)
      } else {
        respond(200, #"{"tags":["3.9","3.10","../bad"]}"#,
                ["Link": #"</v2/library/alpine/tags/list?last=3.10>; rel="next""#])
      }
    case "/v2/library/alpine/manifests/3.10":
      XCTAssertEqual(request.httpMethod, "HEAD")
      XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer testing")
      respond(200, "")
    default: respond(404, "")
    }
  }
}
