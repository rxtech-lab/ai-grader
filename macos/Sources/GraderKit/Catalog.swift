import Foundation

/// A model offered by an agent, as listed by `GET /api/models?agent=`.
package struct ModelOption: Decodable, Identifiable, Hashable {
  package let id: String
  package let name: String
  package init(id: String, name: String) {
    self.id = id
    self.name = name
  }
  package var label: String { name.isEmpty ? id : name }
}

/// A container runtime reported by `GET /api/containers/runtimes`.
package struct RuntimeInfo: Decodable, Identifiable, Hashable {
  package let runtime: String
  package let name: String
  package let supported: Bool
  package let installed: Bool
  package let running: Bool
  package let installable: Bool?
  package let version: String?
  package let detail: String?
  package var id: String { runtime }
}

/// A local image reported by `GET /api/containers/images?runtime=`.
package struct ContainerImage: Decodable, Identifiable, Hashable {
  package let reference: String
  package let id: String
  package let digest: String?
  package let size: String?
  package let created: String?
}

extension Array where Element == ModelOption {
  /// The display name for a model ID, falling back to the ID or the default label.
  package func label(for id: String, empty: String = "Default") -> String {
    if id.isEmpty { return empty }
    return first { $0.id == id }?.label ?? id
  }
}
