import GraderKit
import SwiftUI

enum SettingsCategory: String, CaseIterable, Identifiable {
  case general = "General"
  case agent = "Agent"
  case container = "Container"
  static let storageKey = "settings.category"
  var id: Self { self }
  var symbol: String {
    switch self {
    case .general: return "gearshape"
    case .agent: return "sparkles"
    case .container: return "shippingbox"
    }
  }
}

struct SettingsView: View {
  @ObservedObject var model: Workspace
  @AppStorage(SettingsCategory.storageKey) private var stored = SettingsCategory.general.rawValue
  private var selection: Binding<SettingsCategory?> {
    Binding(
      get: { SettingsCategory(rawValue: stored) ?? .general },
      set: { stored = ($0 ?? .general).rawValue })
  }
  var body: some View {
    NavigationSplitView {
      List(SettingsCategory.allCases, selection: selection) { category in
        Label(category.rawValue, systemImage: category.symbol).tag(category)
      }
      .navigationSplitViewColumnWidth(min: 170, ideal: 180, max: 220)
      .toolbar(removing: .sidebarToggle)
    } detail: {
      Group {
        switch SettingsCategory(rawValue: stored) ?? .general {
        case .general: GeneralSettings(model: model)
        case .agent: AgentSettings(model: model)
        case .container: ContainerSettings(model: model)
        }
      }
      .navigationTitle(stored)
      .disabled(model.client == nil)
      .overlay {
        if model.client == nil {
          ContentUnavailableView(
            "Service Not Running", systemImage: "bolt.horizontal.circle",
            description: Text("Start AI Grader to change settings."))
        }
      }
    }
    .frame(width: 780, height: 560)
  }
}

/// Shared JSON plumbing for the settings panes.
@MainActor private struct SettingsAPI {
  let model: Workspace
  func data(_ path: String, method: String = "GET", body: [String: Any]? = nil, timeout: TimeInterval? = nil)
    async throws -> Data
  {
    guard let client = model.client else { throw GraderError("Start the service.") }
    return try await client.bytes(
      path, generation: model.generation, method: method,
      body: try body.map { try JSONSerialization.data(withJSONObject: $0) }, timeout: timeout)
  }
  func object(_ path: String, method: String = "GET", body: [String: Any]? = nil, timeout: TimeInterval? = nil)
    async throws -> [String: Any]
  {
    let raw = try await data(path, method: method, body: body, timeout: timeout)
    return try JSONSerialization.jsonObject(with: raw) as? [String: Any] ?? [:]
  }
  func decode<T: Decodable>(_ path: String) async throws -> T {
    try JSONDecoder().decode(T.self, from: await data(path))
  }
}

/// Runs a settings operation behind a status overlay and reports failures in an alert.
private struct Activity {
  var label = ""
  var alert = ""
}

private extension View {
  func activity(_ state: Binding<Activity>) -> some View {
    overlay(alignment: .top) {
      if !state.wrappedValue.label.isEmpty {
        StatusOverlay(text: state.wrappedValue.label).padding(.top, 12)
      }
    }
    .disabled(!state.wrappedValue.label.isEmpty)
    .animation(.smooth(duration: 0.2), value: state.wrappedValue.label)
    .alert(
      "Settings",
      isPresented: Binding(
        get: { !state.wrappedValue.alert.isEmpty }, set: { if !$0 { state.wrappedValue.alert = "" } })
    ) {
      Button("OK") { state.wrappedValue.alert = "" }
    } message: {
      Text(state.wrappedValue.alert)
    }
  }
}

@MainActor private func run(
  _ state: Binding<Activity>, _ label: String, done: String? = nil,
  _ operation: @escaping @MainActor () async throws -> Void
) {
  Task {
    state.wrappedValue.label = label
    defer { state.wrappedValue.label = "" }
    do {
      try await operation()
      if let done { state.wrappedValue.alert = done }
    } catch { state.wrappedValue.alert = error.localizedDescription }
  }
}

// MARK: General

private struct GeneralSettings: View {
  @ObservedObject var model: Workspace
  @EnvironmentObject var lifecycle: Lifecycle
  @State private var enabled = false
  @State private var port = 7421
  @State private var url = ""
  @State private var mcpError = ""
  @State private var state = Activity()
  private var version: String {
    let short = Bundle.main.object(forInfoDictionaryKey: "GraderVersion") as? String ?? "development"
    let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
    return "\(short) (\(build))"
  }
  var body: some View {
    Form {
      Section {
        LabeledContent("Version", value: version)
        LabeledContent {
          Button("Check for Updates…") { lifecycle.checkUpdates() }
        } label: {
          Text("Updates")
          if !lifecycle.updateStatus.isEmpty { Text(lifecycle.updateStatus) }
        }
      } header: {
        Text("AI Grader")
      }
      Section {
        Toggle("Gradebook MCP server", isOn: $enabled)
        TextField("Port", value: $port, format: .number.grouping(.never))
          .disabled(!enabled)
        if !url.isEmpty {
          LabeledContent("URL") { Text(url).textSelection(.enabled) }
        }
        if !mcpError.isEmpty { FormError(message: mcpError) }
      } header: {
        Text("MCP Server")
      } footer: {
        HStack {
          Text("Lets local agents read and update this gradebook over MCP.")
          Spacer()
          Button("Apply") { save() }.disabled(model.client == nil)
        }
      }
    }
    .formStyle(.grouped)
    .activity($state)
    .task { await load() }
  }
  private func apply(_ payload: [String: Any]) {
    guard let mcp = payload["mcp"] as? [String: Any] else { return }
    enabled = mcp["enabled"] as? Bool ?? false
    port = mcp["port"] as? Int ?? 7421
    url = mcp["url"] as? String ?? ""
    mcpError = mcp["error"] as? String ?? ""
  }
  private func load() async {
    if let payload = try? await SettingsAPI(model: model).object("/api/settings") { apply(payload) }
  }
  private func save() {
    run($state, enabled ? "Starting MCP server…" : "Stopping MCP server…", done: "MCP settings saved") {
      apply(
        try await SettingsAPI(model: model).object(
          "/api/mcp", method: "PUT", body: ["enabled": enabled, "port": port]))
    }
  }
}

// MARK: Agent

private struct AgentSettings: View {
  @ObservedObject var model: Workspace
  @State private var name = ""
  @State private var concurrency = 3
  @State private var loaded = false
  @State private var catalogError = ""
  @State private var state = Activity()
  private var models: [ModelOption] { model.modelCatalog[""] ?? [] }
  var body: some View {
    Form {
      Section {
        Picker("Grading model", selection: $name) {
          Text("Agent default").tag("")
          if !models.isEmpty { Divider() }
          ForEach(models) { Text($0.label).tag($0.id) }
          if !name.isEmpty && !models.contains(where: { $0.id == name }) {
            Text(name).tag(name)
          }
        }
        Stepper(value: $concurrency, in: 1...32) {
          LabeledContent("Parallel submissions", value: "\(concurrency)")
        }
      } header: {
        Text("Grading")
      } footer: {
        if catalogError.isEmpty {
          Text("Used for grading and as the default Codex model in the Assistant.")
        } else {
          HStack {
            FormError(message: catalogError)
            Button("Retry") { Task { await loadModels(reload: true) } }
          }
        }
      }
      Section {
        HStack {
          Spacer()
          Button("Save") { save() }
            .primaryButtonStyle()
            .keyboardShortcut(.defaultAction)
            .disabled(!loaded)
        }
      }
    }
    .formStyle(.grouped)
    .activity($state)
    .task {
      if let payload = try? await SettingsAPI(model: model).object("/api/settings") {
        name = payload["model"] as? String ?? ""
        concurrency = payload["concurrency"] as? Int ?? 3
        loaded = true
      }
      await loadModels()
    }
  }
  private func loadModels(reload: Bool = false) async {
    catalogError = ""
    do { try await model.loadModels("", reload: reload) } catch {
      catalogError = error.localizedDescription
    }
  }
  private func save() {
    run($state, "Saving agent settings…", done: "Agent settings saved") {
      try await model.action(
        "/api/settings", values: ["model": name, "concurrency": concurrency], method: "PUT")
    }
  }
}

// MARK: Container

private struct ContainerSettings: View {
  @ObservedObject var model: Workspace
  @State private var runtimes: [RuntimeInfo] = []
  @State private var images: [ContainerImage] = []
  @State private var imagesError = ""
  @State private var runtime = "docker"
  @State private var enabled = false
  @State private var image = ""
  @State private var capacity = 3
  @State private var saved: [String: Any] = [:]
  @State private var digest = ""
  @State private var pulling = false
  @State private var removal: ContainerImage?
  @State private var installing = false
  @State private var state = Activity()
  private var api: SettingsAPI { SettingsAPI(model: model) }
  private var current: RuntimeInfo? { runtimes.first { $0.runtime == runtime } }
  private var trimmed: String { image.trimmingCharacters(in: .whitespacesAndNewlines) }

  var body: some View {
    Form {
      runtimeSection
      executionSection
      imagesSection
    }
    .formStyle(.grouped)
    .activity($state)
    .task { await loadAll() }
    .onChange(of: runtime) { _, _ in Task { await loadImages() } }
    .sheet(isPresented: $pulling) {
      PullImageSheet(runtime: current?.name ?? runtime) { reference in
        try await pull(reference)
      }
    }
    .confirmationDialog(
      "Install Apple container?", isPresented: $installing, titleVisibility: .visible
    ) {
      Button("Download and Install") { installRuntime() }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("AI Grader downloads Apple’s latest signed installer from GitHub (about 170 MB), verifies Apple’s signature, and asks for your administrator password to install it.")
    }
    .confirmationDialog(
      "Remove \(removal?.reference ?? "image")?", isPresented: Binding(
        get: { removal != nil }, set: { if !$0 { removal = nil } }),
      titleVisibility: .visible, presenting: removal
    ) { item in
      Button("Remove Image", role: .destructive) { remove(item) }
      Button("Cancel", role: .cancel) {}
    } message: { _ in
      Text("The image is deleted from \(current?.name ?? runtime). You can pull it again later.")
    }
  }

  private var runtimeSection: some View {
    Section {
      Picker("Runtime", selection: $runtime) {
        ForEach(runtimes) { item in
          Text(item.name).tag(item.runtime).disabled(!item.supported)
        }
        if runtimes.isEmpty { Text("Docker").tag("docker") }
      }
      if let current {
        LabeledContent("Version", value: current.version ?? "—")
        LabeledContent("Status") {
          HStack(spacing: 6) {
            Circle().fill(current.running ? Color.green : Color.orange).frame(width: 8, height: 8)
            Text(
              !current.supported ? "Unsupported" : !current.installed ? "Not installed"
                : current.running ? "Running" : "Not running")
          }
        }
        if let detail = current.detail, !detail.isEmpty {
          Text(detail).font(.callout).foregroundStyle(.secondary)
        }
      }
    } header: {
      HStack {
        Text("Runtime")
        Spacer()
        if let current, current.installable == true {
          Button("Install…") { installing = true }
        }
        if let current, current.runtime == "container", current.installed, !current.running {
          Button("Start Service") { startRuntime() }
        }
        Button("Refresh", systemImage: "arrow.clockwise") { Task { await loadAll() } }
          .labelStyle(.iconOnly)
          .buttonStyle(.borderless)
          .help("Refresh runtime status")
      }
    } footer: {
      Text("Docker runs grading containers in Docker Desktop. Apple container runs each one in a lightweight VM on Apple silicon.")
    }
  }

  private var executionSection: some View {
    Section {
      Toggle("Run student code in grading containers", isOn: $enabled)
      LabeledContent("Grading image") {
        HStack(spacing: 6) {
          TextField("Grading image", text: $image, prompt: Text("registry/image:tag"))
            .labelsHidden()
            .textFieldStyle(.roundedBorder)
          Menu {
            if images.isEmpty { Text("No local images") }
            ForEach(images) { item in
              Button(item.reference) { image = item.reference }
            }
          } label: {
            Image(systemName: "chevron.up.chevron.down")
          }
          .menuStyle(.borderlessButton)
          .fixedSize()
          .help("Choose a local image")
        }
      }
      Stepper(value: $capacity, in: 1...16) {
        LabeledContent("Maximum containers", value: "\(capacity)")
      }
      if !digest.isEmpty {
        LabeledContent("Digest") {
          Text(digest).font(.caption.monospaced()).textSelection(.enabled)
        }
      }
    } header: {
      Text("Execution")
    } footer: {
      HStack {
        Text("Containers run student code offline and in isolation while grading.")
        Spacer()
        Button("Test Image") { testImage() }.disabled(trimmed.isEmpty)
        Button("Save") { save() }
          .primaryButtonStyle()
          .disabled(trimmed.isEmpty)
      }
    }
  }

  private var imagesSection: some View {
    Section {
      if !imagesError.isEmpty {
        FormError(message: imagesError)
      } else if images.isEmpty {
        Text("No local images").foregroundStyle(.secondary)
      }
      ForEach(images) { item in
        HStack(spacing: 10) {
          Image(systemName: "shippingbox").foregroundStyle(.secondary)
          VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
              Text(item.reference).lineLimit(1).truncationMode(.middle)
              if item.reference == saved["image"] as? String && runtime == saved["runtime"] as? String {
                Text("In use").font(.caption2.weight(.semibold))
                  .padding(.horizontal, 6).padding(.vertical, 1)
                  .background(.tint.opacity(0.18), in: Capsule())
              }
            }
            Text([item.size, item.created.map(shortDate)].compactMap { $0 }.filter { !$0.isEmpty }
              .joined(separator: " · "))
              .font(.caption).foregroundStyle(.secondary)
          }
          Spacer()
          Menu {
            Button("Use for Grading", systemImage: "checkmark.circle") { image = item.reference }
            Button("Pull Latest", systemImage: "arrow.down.circle") {
              run($state, "Pulling \(item.reference)…", done: "Pulled \(item.reference)") {
                try await pull(item.reference)
              }
            }
            .disabled(item.reference.hasPrefix("sha256:"))
            Divider()
            Button("Remove…", systemImage: "trash", role: .destructive) { removal = item }
          } label: {
            Image(systemName: "ellipsis.circle")
          }
          .menuStyle(.borderlessButton)
          .menuIndicator(.hidden)
          .fixedSize()
        }
        .contextMenu {
          Button("Use for Grading") { image = item.reference }
          Button("Remove…", role: .destructive) { removal = item }
        }
      }
    } header: {
      HStack {
        Text("Images")
        Spacer()
        Button("Pull Image…", systemImage: "arrow.down.circle") { pulling = true }
          .disabled(current?.running != true)
      }
    }
  }

  private func shortDate(_ text: String) -> String {
    let iso = ISO8601DateFormatter()
    if let date = iso.date(from: text) { return date.formatted(date: .abbreviated, time: .omitted) }
    return text
  }

  private func loadAll() async {
    do {
      let diagnostics = try await api.object("/api/containers")
      let settings = diagnostics["settings"] as? [String: Any] ?? [:]
      saved = settings
      runtime = settings["runtime"] as? String ?? "docker"
      enabled = settings["enabled"] as? Bool ?? false
      image = settings["image"] as? String ?? ""
      capacity = settings["capacity"] as? Int ?? 3
      digest = diagnostics["digest"] as? String ?? ""
    } catch { state.alert = error.localizedDescription }
    runtimes = (try? await api.decode("/api/containers/runtimes")) ?? []
    await loadImages()
  }
  private func loadImages() async {
    imagesError = ""
    do {
      images = try await api.decode("/api/containers/images?runtime=\(runtime)")
    } catch {
      images = []
      imagesError = current?.running == false
        ? (current?.detail ?? "The runtime is not running.") : error.localizedDescription
    }
  }
  private func pull(_ reference: String) async throws {
    _ = try await api.object(
      "/api/containers/images/pull", method: "POST", body: ["runtime": runtime, "image": reference],
      timeout: 620)
    await loadImages()
  }
  private func remove(_ item: ContainerImage) {
    run($state, "Removing \(item.reference)…") {
      _ = try await api.data(
        "/api/containers/images/remove", method: "POST",
        body: ["runtime": runtime, "image": item.reference])
      await loadImages()
    }
  }
  private func installRuntime() {
    run($state, "Downloading and installing Apple container…", done: "Apple container installed. Start the service to use it.") {
      runtimes = try JSONDecoder().decode(
        [RuntimeInfo].self,
        from: await api.data("/api/containers/runtimes/\(runtime)/install", method: "POST", timeout: 1260))
      await loadImages()
    }
  }
  private func startRuntime() {
    run($state, "Starting \(current?.name ?? runtime)…") {
      runtimes = try JSONDecoder().decode(
        [RuntimeInfo].self,
        from: await api.data("/api/containers/runtimes/\(runtime)/start", method: "POST", timeout: 200))
      await loadImages()
    }
  }
  private var config: [String: Any] {
    ["enabled": enabled, "runtime": runtime, "image": trimmed, "capacity": capacity]
  }
  private func testImage() {
    run($state, "Checking image…") {
      let result = try await api.object(
        "/api/containers/pull", method: "POST", body: ["runtime": runtime, "image": trimmed],
        timeout: 620)
      digest = result["digest"] as? String ?? ""
      state.alert = "The image is available."
      await loadImages()
    }
  }
  private func save() {
    run($state, enabled ? "Preparing grading image…" : "Saving container settings…",
      done: "Container settings saved")
    {
      if enabled {
        _ = try await api.object(
          "/api/containers/pull", method: "POST", body: ["runtime": runtime, "image": trimmed],
          timeout: 620)
        state.label = "Applying container settings…"
      }
      let diagnostics = try await api.object(
        "/api/containers/settings", method: "PUT", body: ["settings": config, "cancelActive": false],
        timeout: 300)
      saved = diagnostics["settings"] as? [String: Any] ?? config
      digest = diagnostics["digest"] as? String ?? ""
      await loadImages()
    }
  }
}

/// A dedicated sheet for pulling an image into the selected runtime.
private struct PullImageSheet: View {
  let runtime: String
  let pull: (String) async throws -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var reference = ""
  @State private var busy = false
  @State private var error = ""
  private var trimmed: String { reference.trimmingCharacters(in: .whitespacesAndNewlines) }
  var body: some View {
    NavigationStack {
      Form {
        Section {
          TextField("Image", text: $reference, prompt: Text("ghcr.io/owner/image:tag"))
            .onSubmit(submit)
        } footer: {
          Text("Downloads the image from its registry into \(runtime).")
        }
        if !error.isEmpty { Section { FormError(message: error) } }
      }
      .formStyle(.grouped)
      .navigationTitle("Pull Image")
      .toolbar {
        ToolbarItem(placement: .cancellationAction) {
          Button("Cancel") { dismiss() }
        }
        ToolbarItem(placement: .confirmationAction) {
          Button("Pull", action: submit).disabled(trimmed.isEmpty)
        }
      }
    }
    .frame(minWidth: 460, idealWidth: 460, minHeight: 260, idealHeight: 260)
    .frame(maxHeight: .infinity)
    .disabled(busy)
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Pulling \(trimmed)…").padding(.top, 14) }
    }
  }
  private func submit() {
    guard !trimmed.isEmpty, !busy else { return }
    Task {
      busy = true
      error = ""
      defer { busy = false }
      do {
        try await pull(trimmed)
        dismiss()
      } catch { self.error = error.localizedDescription }
    }
  }
}
