import GraderKit
import SwiftUI

struct SettingsView: View {
  @ObservedObject var model: Workspace
  @EnvironmentObject var lifecycle: Lifecycle
  @State private var name = ""
  @State private var concurrency = 3
  @State private var enabled = false
  @State private var port = 7421
  @State private var status = ""
  @State private var busy = false
  @State private var loaded = false
  private var version: String {
    let short = Bundle.main.object(forInfoDictionaryKey: "GraderVersion") as? String ?? "development"
    let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
    return "\(short) (\(build))"
  }
  var body: some View {
    Form {
      Section {
        TextField("Grading model", text: $name, prompt: Text("Default"))
        Stepper(value: $concurrency, in: 1...32) {
          LabeledContent("Parallel submissions", value: "\(concurrency)")
        }
      } header: {
        Text("Grading")
      } footer: {
        Text("Leave the model empty to use the agent’s default.")
      }
      Section {
        Toggle("Gradebook MCP server", isOn: $enabled)
        TextField("Port", value: $port, format: .number.grouping(.never))
          .disabled(!enabled)
      } header: {
        Text("MCP Server")
      } footer: {
        Text("Lets local agents read and update this gradebook over MCP.")
      }
      Section {
        LabeledContent("Version", value: version)
        HStack {
          Button("Check for Updates…") { lifecycle.checkUpdates() }
          Spacer()
          if !lifecycle.updateStatus.isEmpty {
            Text(lifecycle.updateStatus).foregroundStyle(.secondary)
          }
        }
      } header: {
        Text("Updates")
      }
      Section {
        HStack {
          Spacer()
          Button("Save Settings") { save() }
            .primaryButtonStyle()
            .keyboardShortcut(.defaultAction)
            .disabled(model.client == nil || !loaded)
        }
      }
    }
    .formStyle(.grouped)
    .frame(width: 500)
    .fixedSize(horizontal: false, vertical: true)
    .disabled(busy)
    .task {
      if let client = model.client,
        let data = try? await client.bytes("/api/settings", generation: model.generation),
        let payload = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
        name = payload["model"] as? String ?? ""
        concurrency = payload["concurrency"] as? Int ?? 3
        if let mcp = payload["mcp"] as? [String: Any] {
          enabled = mcp["enabled"] as? Bool ?? false
          port = mcp["port"] as? Int ?? 7421
        }
      }
      loaded = true
    }
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Saving settings…").padding(.top, 12) }
    }
    .alert(
      "Settings", isPresented: Binding(get: { !status.isEmpty }, set: { if !$0 { status = "" } })
    ) {
      Button("OK") { status = "" }
    } message: {
      Text(status)
    }
  }
  private func save() {
    Task {
      busy = true
      defer { busy = false }
      do {
        try await model.action(
          "/api/settings", values: ["model": name, "concurrency": concurrency], method: "PUT")
        try await model.action(
          "/api/mcp", values: ["enabled": enabled, "port": port], method: "PUT")
        status = "Settings saved"
      } catch { status = error.localizedDescription }
    }
  }
}
