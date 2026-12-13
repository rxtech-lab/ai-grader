import GraderKit
import SwiftUI

struct AgentSettings: View {
  @ObservedObject var model: Workspace
  var teamOnly = false
  @State private var instructions = ""
  @State private var reviewEnabled = false
  @State private var reviewer = "codex"
  @State private var reviewerModel = ""
  @State private var reviewerInstructions = ""
  @State private var gradingAgent = "codex"
  @State private var modelName = ""
  @State private var concurrency = 3
  @State private var loaded = false
  @State private var catalogError = ""
  @State private var runtimes: [AgentRuntimeInfo] = []
  @State private var acpClients: [ACPClientInfo] = []
  @State private var registryError = ""
  @State private var showingRegistry = false
  @State private var signInTarget: ACPClientInfo?
  @State private var signOutTarget: ACPClientInfo?
  @State private var uninstallTarget: ACPClientInfo?
  @State private var state = Activity()

  private var api: SettingsAPI { SettingsAPI(model: model) }

  private var featuredAndInstalled: [ACPClientInfo] {
    acpClients.filter { $0.firstClass || $0.installed }
  }
  private var gradingAgentOptions: [(String, String)] {
    var list: [(String, String)] = [("codex", "Codex")]
    for client in model.acpClients {
      let suffix = client.firstClass == true ? " (First-class ACP)" : " (ACP)"
      list.append((client.agentKey, client.name + suffix))
    }
    return list
  }

  var body: some View {
    Form {
      gradingSection
      if !teamOnly {
        runtimesSection
        acpClientsSection
      }
    }
    .formStyle(.grouped)
    .activity($state)
    .task { await loadAll(refresh: false) }
    .task(id: [gradingAgent, reviewEnabled ? reviewer : ""]) {
      if loaded { await loadModels() }
    }
    .sheet(isPresented: $showingRegistry) {
      ACPRegistrySheet(
        model: model,
        clients: acpClients,
        registryError: registryError,
        onRefresh: { await loadAll(refresh: true) },
        onChanged: { await loadAll(refresh: false) },
        onSignIn: { client in
          showingRegistry = false
          signInTarget = client
        }
      )
    }
    .sheet(item: $signInTarget) { client in
      ACPSignInSheet(model: model, client: client) {
        await loadAll(refresh: false)
      }
    }
    .confirmationDialog(
      "Sign out of \(signOutTarget?.name ?? "ACP client")?",
      isPresented: Binding(get: { signOutTarget != nil }, set: { if !$0 { signOutTarget = nil } }),
      titleVisibility: .visible,
      presenting: signOutTarget
    ) { client in
      Button("Sign Out", role: .destructive) { signOut(client) }
      Button("Cancel", role: .cancel) {}
    } message: { client in
      Text("This clears saved credentials for \(client.name). You can sign in again anytime.")
    }
    .confirmationDialog(
      "Uninstall \(uninstallTarget?.name ?? "ACP client")?",
      isPresented: Binding(get: { uninstallTarget != nil }, set: { if !$0 { uninstallTarget = nil } }),
      titleVisibility: .visible,
      presenting: uninstallTarget
    ) { client in
      Button("Uninstall", role: .destructive) { uninstall(client) }
      Button("Cancel", role: .cancel) {}
    } message: { client in
      Text("Removes the downloaded \(client.name) ACP client and its stored credentials.")
    }
  }

  @ViewBuilder
  private func roleFields(agent: Binding<String>, selection: Binding<String>, guidance: Binding<String>) -> some View {
    let key = agent.wrappedValue
    let models = model.modelCatalog[key] ?? []
    Picker("Agent", selection: Binding(get: { key }, set: {
      if $0 != key { selection.wrappedValue = "" }
      agent.wrappedValue = $0
    })) {
      ForEach(gradingAgentOptions, id: \.0) { Text($0.1).tag($0.0) }
      if !gradingAgentOptions.contains(where: { $0.0 == key }) {
        Text(key + " (unavailable)").tag(key)
      }
    }
    Picker("Model", selection: selection) {
      Text("Agent default").tag("")
      ForEach(models) { Text($0.label).tag($0.id) }
      if !selection.wrappedValue.isEmpty && !models.contains(where: { $0.id == selection.wrappedValue }) {
        Text(selection.wrappedValue).tag(selection.wrappedValue)
      }
    }
    TextField("Instructions", text: guidance, prompt: Text("Optional instructions for this role"), axis: .vertical)
      .lineLimit(2...6)
  }

  @ViewBuilder private var gradingSection: some View {
    Section("Main Grader") {
      roleFields(agent: $gradingAgent, selection: $modelName, guidance: $instructions)
    }
    Section {
      Toggle("Review before saving", isOn: $reviewEnabled)
      if reviewEnabled {
        roleFields(agent: $reviewer, selection: $reviewerModel, guidance: $reviewerInstructions)
      }
    } header: {
      Text("Reviewer")
    } footer: {
      Text("The reviewer checks the submission, draft grades and instructor replies before saving final grades.")
    }
    Section {
      Stepper(value: $concurrency, in: 1...16) {
        LabeledContent("Parallel submissions", value: "\(concurrency)")
      }
    } header: {
      Text("Grading")
    } footer: {
      VStack(alignment: .leading, spacing: 8) {
        if !catalogError.isEmpty {
          HStack {
            FormError(message: catalogError)
            Button("Retry") { Task { await loadModels(reload: true) } }
          }
        }
        HStack {
          Text("Applies to new grading jobs across this workspace.")
          Spacer()
          Button("Save") { saveGrading() }
            .primaryButtonStyle()
            .disabled(!loaded)
        }
      }
    }
  }

  private var runtimesSection: some View {
    Section {
      if runtimes.isEmpty {
        Text("Checking installed runtimes…").foregroundStyle(.secondary)
      }
      ForEach(runtimes) { runtime in
        HStack(spacing: 10) {
          Circle()
            .fill(runtime.installed ? Color.green : Color.orange)
            .frame(width: 8, height: 8)
          VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
              Text(runtime.name).fontWeight(.medium)
              if runtime.firstClass == true {
                badge("First-class", tint: .accentColor)
              }
              if runtime.updateAvailable, let latest = runtime.latestVersion {
                badge("Update v\(latest)", tint: .orange)
              }
            }
            Text(runtimeSubtitle(runtime))
              .font(.caption)
              .foregroundStyle(.secondary)
          }
          Spacer()
          if runtime.installed {
            Button("Update") { updateRuntime(runtime) }
              .disabled(!runtime.canUpdate)
          } else if runtime.canInstall {
            Button("Install") { installRuntime(runtime) }
          }
        }
      }
    } header: {
      HStack {
        Text("Runtimes & Updates")
        Spacer()
        Button("Check for Updates", systemImage: "arrow.clockwise") {
          run($state, "Checking runtime versions…", done: "Runtime versions checked") {
            await loadAll(refresh: true)
          }
        }
        .buttonStyle(.borderless)
      }
    } footer: {
      Text("Updates Codex, Claude Code, Google Antigravity, and installed ACP runtimes.")
    }
  }
}

extension AgentSettings {
  private var acpClientsSection: some View {
    Section {
      if !registryError.isEmpty {
        FormError(message: "ACP registry offline: \(registryError)")
      }
      ForEach(featuredAndInstalled) { client in
        HStack(spacing: 10) {
          Image(systemName: client.firstClass ? "sparkles" : "cpu")
            .foregroundStyle(client.firstClass ? Color.accentColor : Color.secondary)
          VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
              Text(client.name).fontWeight(.medium)
              if client.firstClass {
                badge("First-class", tint: .accentColor)
              }
              if client.installed {
                badge(
                  client.authenticated == true ? "Signed in" : "Not signed in",
                  tint: client.authenticated == true ? .green : .orange)
              }
              if let ver = client.installedVersion, !ver.isEmpty {
                Text("v\(ver)").font(.caption).foregroundStyle(.secondary)
              }
            }
            Text(client.authDetail ?? client.description)
              .font(.caption)
              .foregroundStyle(.secondary)
              .lineLimit(2)
          }
          Spacer()
          if client.installed {
            if client.authenticated == true {
              Button("Sign Out") { signOutTarget = client }
            } else {
              Button("Sign In…") { signInTarget = client }
            }
            Menu {
              Button("Sign In / Switch Account…", systemImage: "person.badge.key") {
                signInTarget = client
              }
              if client.canUpdate {
                Button("Update", systemImage: "arrow.down.circle") { updateACP(client) }
              }
              if client.authenticated == true {
                Button("Sign Out…", systemImage: "rectangle.portrait.and.arrow.right") {
                  signOutTarget = client
                }
              }
              if client.canUninstall {
                Divider()
                Button("Uninstall…", systemImage: "trash", role: .destructive) {
                  uninstallTarget = client
                }
              }
            } label: {
              Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
          } else {
            Button("Download") { downloadACP(client) }
              .disabled(!client.installable)
          }
        }
      }
    } header: {
      HStack {
        Text("ACP Clients")
        Spacer()
        Button("Download ACP Clients…", systemImage: "arrow.down.circle") {
          showingRegistry = true
        }
      }
    }
  }

  private func badge(_ text: String, tint: Color) -> some View {
    Text(text)
      .font(.caption2.weight(.semibold))
      .padding(.horizontal, 6)
      .padding(.vertical, 1)
      .background(tint.opacity(0.18), in: Capsule())
  }

  private func runtimeSubtitle(_ runtime: AgentRuntimeInfo) -> String {
    var parts: [String] = []
    if runtime.installed {
      parts.append(runtime.version.map { "v\($0)" } ?? "Installed")
      if let method = runtime.installMethod, !method.isEmpty {
        parts.append("via \(method)")
      }
      if let auth = runtime.authDetail, !auth.isEmpty {
        parts.append(auth)
      }
    } else {
      parts.append("Not installed")
      if let detail = runtime.detail, !detail.isEmpty {
        parts.append(detail)
      }
    }
    return parts.joined(separator: " · ")
  }
}

private extension AgentSettings {
  func loadAll(refresh: Bool) async {
    if let payload = try? await api.object("/api/settings") {
      gradingAgent = payload["gradingAgent"] as? String ?? "codex"
      modelName = payload["model"] as? String ?? ""
      concurrency = payload["concurrency"] as? Int ?? 3
      if let team = payload["gradingTeam"] as? [String: Any] {
        instructions = team["instructions"] as? String ?? ""
        reviewEnabled = team["enabled"] as? Bool ?? false
        if let key = team["reviewer"] as? String, !key.isEmpty { reviewer = key }
        reviewerModel = team["reviewerModel"] as? String ?? ""
        reviewerInstructions = team["reviewerInstructions"] as? String ?? ""
      }
      loaded = true
    }
    await model.refreshAgentCatalog()
    if teamOnly { await loadModels(); return }
    let query = refresh ? "?refresh=1" : ""
    if let list: [AgentRuntimeInfo] = try? await api.decode("/api/agents/runtimes" + query) {
      runtimes = list
    }
    if let snap: ACPClientsSnapshot = try? await api.decode("/api/acp/clients" + query) {
      acpClients = snap.clients
      registryError = snap.registryError ?? ""
    }
    await loadModels()
  }

  func loadModels(reload: Bool = false) async {
    catalogError = ""
    do {
      try await model.loadModels(gradingAgent, reload: reload)
      if reviewEnabled && reviewer != gradingAgent {
        try await model.loadModels(reviewer, reload: reload)
      }
    } catch {
      catalogError = error.localizedDescription
    }
  }

  func saveGrading() {
    run($state, "Saving agent settings…", done: "Agent settings saved") {
      try await model.action(
        "/api/settings",
        values: ["gradingAgent": gradingAgent, "model": modelName, "concurrency": concurrency,
          "gradingTeam": ["instructions": instructions, "enabled": reviewEnabled,
            "reviewer": reviewer, "reviewerModel": reviewerModel,
            "reviewerInstructions": reviewerInstructions] as [String: Any]],
        method: "PUT")
      await model.refreshAgentCatalog()
    }
  }

  func updateRuntime(_ runtime: AgentRuntimeInfo) {
    run($state, "Updating \(runtime.name)…") {
      let result: RuntimeUpdateResult = try await api.decode(
        "/api/agents/runtimes/\(runtime.id)/update", method: "POST", body: [:], timeout: 620)
      await loadAll(refresh: false)
      state.alert = result.message
    }
  }

  func installRuntime(_ runtime: AgentRuntimeInfo) {
    run($state, "Installing \(runtime.name)…") {
      let result: RuntimeUpdateResult = try await api.decode(
        "/api/agents/runtimes/\(runtime.id)/install", method: "POST", body: [:], timeout: 620)
      await loadAll(refresh: false)
      state.alert = result.message
    }
  }

  func downloadACP(_ client: ACPClientInfo) {
    run($state, "Downloading \(client.name)…", done: "Downloaded \(client.name).") {
      let _: ACPClientInfo = try await api.decode(
        "/api/acp/clients/\(client.id)/install", method: "POST", body: [:], timeout: 620)
      await loadAll(refresh: false)
    }
  }

  func updateACP(_ client: ACPClientInfo) {
    run($state, "Updating \(client.name)…", done: "Updated \(client.name).") {
      _ = try await api.object(
        "/api/acp/clients/\(client.id)/update", method: "POST", body: [:], timeout: 620)
      await loadAll(refresh: false)
    }
  }

  func signOut(_ client: ACPClientInfo) {
    run($state, "Signing out of \(client.name)…", done: "Signed out of \(client.name).") {
      let _: ACPClientInfo = try await api.decode(
        "/api/acp/clients/\(client.id)/signout", method: "POST", body: [:], timeout: 60)
      await loadAll(refresh: false)
    }
  }

  func uninstall(_ client: ACPClientInfo) {
    run($state, "Uninstalling \(client.name)…", done: "Uninstalled \(client.name).") {
      _ = try await api.data("/api/acp/clients/\(client.id)", method: "DELETE")
      if gradingAgent == client.agentKey {
        gradingAgent = "codex"
        modelName = ""
      }
      await loadAll(refresh: false)
    }
  }
}

/// Dedicated full-height sheet for browsing and downloading ACP clients.
private struct ACPRegistrySheet: View {
  @ObservedObject var model: Workspace
  let clients: [ACPClientInfo]
  let registryError: String
  let onRefresh: @MainActor () async -> Void
  let onChanged: @MainActor () async -> Void
  let onSignIn: (ACPClientInfo) -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var query = ""
  @State private var busyLabel = ""
  @State private var error = ""

  private var api: SettingsAPI { SettingsAPI(model: model) }
  private var filtered: [ACPClientInfo] {
    let term = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if term.isEmpty { return clients }
    return clients.filter {
      $0.name.lowercased().contains(term)
        || $0.id.lowercased().contains(term)
        || $0.description.lowercased().contains(term)
    }
  }

  var body: some View {
    NavigationStack {
      Form {
        Section {
          TextField("Search ACP clients", text: $query, prompt: Text("Antigravity, Gemini, OpenCode…"))
        }
        if !registryError.isEmpty {
          Section { FormError(message: "ACP registry offline: \(registryError)") }
        }
        if !error.isEmpty {
          Section { FormError(message: error) }
        }
        Section("Available Clients") {
          if filtered.isEmpty {
            Text("No matching ACP clients.").foregroundStyle(.secondary)
          }
          ForEach(filtered) { client in
            HStack(spacing: 10) {
              VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                  Text(client.name).fontWeight(.medium)
                  if client.firstClass {
                    Text("First-class")
                      .font(.caption2.weight(.semibold))
                      .padding(.horizontal, 6).padding(.vertical, 1)
                      .background(.tint.opacity(0.18), in: Capsule())
                  }
                  if let ver = client.latestVersion, !ver.isEmpty {
                    Text("v\(ver)").font(.caption).foregroundStyle(.secondary)
                  }
                }
                Text(client.description.isEmpty ? (client.detail ?? "") : client.description)
                  .font(.caption).foregroundStyle(.secondary).lineLimit(2)
              }
              Spacer()
              if client.installed {
                Button(client.authenticated == true ? "Account…" : "Sign In…") {
                  onSignIn(client)
                }
              } else {
                Button("Download") { install(client) }
                  .disabled(!client.installable)
              }
            }
          }
        }
      }
      .formStyle(.grouped)
      .navigationTitle("Download ACP Clients")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Done") { dismiss() }
        }
        ToolbarItem(placement: .automatic) {
          Button("Refresh", systemImage: "arrow.clockwise") {
            Task {
              busyLabel = "Refreshing ACP registry…"
              defer { busyLabel = "" }
              await onRefresh()
            }
          }
        }
      }
    }
    .frame(minWidth: 560, idealWidth: 620, minHeight: 460, idealHeight: 520)
    .frame(maxHeight: .infinity)
    .disabled(!busyLabel.isEmpty)
    .overlay(alignment: .top) {
      if !busyLabel.isEmpty { StatusOverlay(text: busyLabel).padding(.top, 14) }
    }
  }

  private func install(_ client: ACPClientInfo) {
    Task {
      busyLabel = "Downloading \(client.name)…"
      error = ""
      defer { busyLabel = "" }
      do {
        let _: ACPClientInfo = try await api.decode(
          "/api/acp/clients/\(client.id)/install", method: "POST", body: [:], timeout: 620)
        await onChanged()
      } catch {
        self.error = error.localizedDescription
      }
    }
  }
}

/// Dedicated full-height sheet for signing into an ACP client.
private struct ACPSignInSheet: View {
  @ObservedObject var model: Workspace
  let client: ACPClientInfo
  let onSignedIn: @MainActor () async -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var methods: [ACPAuthMethod] = []
  @State private var methodId = ""
  @State private var apiKey = ""
  @State private var probing = false
  @State private var busy = false
  @State private var error = ""

  private var api: SettingsAPI { SettingsAPI(model: model) }
  private var selectedMethod: ACPAuthMethod? { methods.first { $0.id == methodId } }
  private var needsKey: Bool {
    selectedMethod?.kind == "api_key" || (!probing && methods.isEmpty)
  }

  var body: some View {
    NavigationStack {
      Form {
        Section {
          if probing && methods.isEmpty {
            HStack(spacing: 8) {
              ProgressView().controlSize(.small)
              Text("Checking authentication methods…").foregroundStyle(.secondary)
            }
          } else if !methods.isEmpty {
            Picker("Authentication method", selection: $methodId) {
              ForEach(methods) { method in
                Text(method.name.isEmpty ? method.id : method.name).tag(method.id)
              }
            }
            .pickerStyle(.radioGroup)
            if let desc = selectedMethod?.description, !desc.isEmpty {
              Text(desc).font(.caption).foregroundStyle(.secondary)
            }
          }
          if needsKey {
            SecureField(
              selectedMethod?.envVar.map { "API Key (\($0))" } ?? "API Key",
              text: $apiKey)
          }
        } header: {
          Text(client.name)
        } footer: {
          if selectedMethod?.kind == "oauth" {
            Text("Sign In opens your default browser to authenticate your account.")
          }
        }
        if !error.isEmpty {
          Section { FormError(message: error) }
        }
      }
      .formStyle(.grouped)
      .navigationTitle("Sign In")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Sign In", action: submit)
            .disabled(busy || (needsKey && apiKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty))
        }
      }
    }
    .frame(minWidth: 460, idealWidth: 480, minHeight: 320, idealHeight: 360)
    .frame(maxHeight: .infinity)
    .disabled(busy)
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Signing in to \(client.name)…").padding(.top, 14) }
    }
    .task {
      methods = client.authMethods ?? []
      methodId = methods.first?.id ?? ""
      probing = true
      defer { probing = false }
      if let fresh: ACPClientInfo = try? await api.decode("/api/acp/clients/\(client.id)/auth") {
        if let list = fresh.authMethods, !list.isEmpty {
          methods = list
          if methodId.isEmpty { methodId = list[0].id }
        }
      }
    }
  }

  private func submit() {
    guard !busy else { return }
    Task {
      busy = true
      error = ""
      defer { busy = false }
      do {
        var payload: [String: Any] = ["methodId": methodId]
        let trimmed = apiKey.trimmingCharacters(in: .whitespacesAndNewlines)
        if needsKey && !trimmed.isEmpty {
          payload["apiKey"] = trimmed
          if let env = selectedMethod?.envVar { payload["envVar"] = env }
        }
        let _: ACPClientInfo = try await api.decode(
          "/api/acp/clients/\(client.id)/signin", method: "POST", body: payload, timeout: 320)
        await onSignedIn()
        dismiss()
      } catch {
        self.error = error.localizedDescription
      }
    }
  }
}
