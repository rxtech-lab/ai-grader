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

/// An authentication method advertised by an ACP client.
package struct ACPAuthMethod: Decodable, Identifiable, Hashable {
  package let id: String
  package let name: String
  package let description: String?
  package let kind: String?
  package let envVar: String?
}

/// Lightweight installed ACP client info exposed in `GET /api/settings`.
package struct ACPClientSummary: Decodable, Identifiable, Hashable {
  package let id: String
  package let agentKey: String
  package let name: String
  package let firstClass: Bool?
  package let version: String?
  package let authenticated: Bool?
}

/// Full ACP client status reported by `GET /api/acp/clients`.
package struct ACPClientInfo: Decodable, Identifiable, Hashable {
  package let id: String
  package let agentKey: String
  package let name: String
  package let description: String
  package let repository: String?
  package let website: String?
  package let icon: String?
  package let firstClass: Bool
  package let featured: Bool
  package let installed: Bool
  package let installable: Bool
  package let installMethod: String?
  package let installedVersion: String?
  package let latestVersion: String?
  package let updateAvailable: Bool
  package let canUpdate: Bool
  package let canUninstall: Bool
  package let binaryPath: String?
  package let authenticated: Bool?
  package let authStatus: String?
  package let authDetail: String?
  package let authMethods: [ACPAuthMethod]?
  package let detail: String?
}

/// Snapshot returned by `GET /api/acp/clients`.
package struct ACPClientsSnapshot: Decodable {
  package let registryError: String?
  package let clients: [ACPClientInfo]
}

/// Runtime version and update status returned by `GET /api/agents/runtimes`.
package struct AgentRuntimeInfo: Decodable, Identifiable, Hashable {
  package let id: String
  package let name: String
  package let kind: String
  package let firstClass: Bool?
  package let installed: Bool
  package let binary: String?
  package let version: String?
  package let latestVersion: String?
  package let updateAvailable: Bool
  package let installMethod: String?
  package let canInstall: Bool
  package let canUpdate: Bool
  package let authenticated: Bool?
  package let authDetail: String?
  package let detail: String?
}

/// Result returned by `POST /api/agents/runtimes/{id}/update` or `/install`.
package struct RuntimeUpdateResult: Decodable {
  package let runtime: AgentRuntimeInfo
  package let message: String
  package let output: String?
}

extension Array where Element == ModelOption {
  /// The display name for a model ID, falling back to the ID or the default label.
  package func label(for id: String, empty: String = "Default") -> String {
    if id.isEmpty { return empty }
    return first { $0.id == id }?.label ?? id
  }
}
