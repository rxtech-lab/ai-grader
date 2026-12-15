import GraderKit
import SwiftUI

enum SettingsCategory: String, CaseIterable, Identifiable {
  case general = "General"
  case agent = "Agent"
  case container = "Container"
  case github = "GitHub"
  static let storageKey = "settings.category"
  var id: Self { self }
  var symbol: String {
    switch self {
    case .general: return "gearshape"
    case .agent: return "sparkles"
    case .container: return "shippingbox"
    case .github: return "chevron.left.forwardslash.chevron.right"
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
        case .github: GitHubSettings(model: model)
        }
      }
      .disabled(model.client == nil)
      .overlay {
        if model.client == nil {
          ContentUnavailableView(
            "Service Not Running", systemImage: "bolt.horizontal.circle",
            description: Text("Start AI Grader to change settings."))
        }
      }
    }
    .frame(width: 820, height: 620)
    // Settings can restore its own title bar after the scene style is applied.
    .background(WorkspaceWindow { window in
      window.titleVisibility = .hidden
      window.titlebarAppearsTransparent = true
      window.titlebarSeparatorStyle = .none
    })
  }
}

/// Shared JSON plumbing for the settings panes.
@MainActor struct SettingsAPI {
  let model: Workspace
  func data(
    _ path: String, method: String = "GET", body: [String: Any]? = nil, timeout: TimeInterval? = nil
  ) async throws -> Data {
    guard let client = model.client else { throw GraderError("Start the service.") }
    return try await client.bytes(
      path, generation: model.generation, method: method,
      body: try body.map { try JSONSerialization.data(withJSONObject: $0) }, timeout: timeout)
  }
  func object(
    _ path: String, method: String = "GET", body: [String: Any]? = nil, timeout: TimeInterval? = nil
  ) async throws -> [String: Any] {
    let raw = try await data(path, method: method, body: body, timeout: timeout)
    return try JSONSerialization.jsonObject(with: raw) as? [String: Any] ?? [:]
  }
  func decode<T: Decodable>(
    _ path: String, method: String = "GET", body: [String: Any]? = nil, timeout: TimeInterval? = nil
  ) async throws -> T {
    try JSONDecoder().decode(T.self, from: await data(path, method: method, body: body, timeout: timeout))
  }
}

/// Runs a settings operation behind a status overlay and reports failures in an alert.
struct Activity {
  var label = ""
  var alert = ""
}

extension View {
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

@MainActor func run(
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
      NotificationSettingsSection(notifier: model.notifier)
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

private struct NotificationSettingsSection: View {
  @ObservedObject var notifier: GradingNotifier

  var body: some View {
    Section {
      Toggle("Notify when grading completes", isOn: $notifier.enabled)
        .onChange(of: notifier.enabled) { _, isEnabled in
          if isEnabled { Task { _ = await notifier.requestAuthorizationIfNeeded() } }
        }
      if notifier.enabled && notifier.authorizationStatus == .denied {
        LabeledContent {
          Button("Open System Settings…") { notifier.openSystemSettings() }
        } label: {
          Text("Notifications are disabled in System Settings.")
            .foregroundStyle(.secondary)
        }
      }
    } header: {
      Text("Notifications")
    } footer: {
      Text("Sends a macOS notification when a grading or group identification batch finishes.")
    }
    .task { await notifier.refreshStatus() }
    .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
      Task { await notifier.refreshStatus() }
    }
  }
}

// MARK: Container

private struct GradingStatus {
  let phase: String
  let admitting: Bool
  let detail: String

  init(_ diagnostics: [String: Any]) {
    phase = diagnostics["phase"] as? String ?? ""
    admitting = diagnostics["admitting"] as? Bool ?? false
    detail = diagnostics["detail"] as? String ?? ""
  }

  var label: String {
    if admitting { return "Accepting jobs" }
    switch phase {
    case "blocked": return "Blocked"
    case "reconciling": return "Recovering containers…"
    case "warming": return "Preparing grading container…"
    case "draining": return "Finishing active jobs…"
    default: return "Waiting for recovery"
    }
  }
}

private struct ContainerSettings: View {
  @ObservedObject var model: Workspace
  @State private var runtimes: [RuntimeInfo] = []
  @State private var gradingStatus: GradingStatus?
  @State private var gradingStatusError = ""
  @State private var images: [ContainerImage] = []
  @State private var imagesError = ""
  @State private var runtime = "docker"
  @State private var enabled = false
  @State private var choice = GradingImageChoice()
  @State private var loaded = false
  @State private var managing = false
  @State private var tested = ""
  @State private var capacity = 3
  @State private var saved: [String: Any] = [:]
  @State private var digest = ""
  @State private var pulling = false
  @State private var removal: ContainerImage?
  @State private var installing = false
  @State private var state = Activity()
  private var api: SettingsAPI { SettingsAPI(model: model) }
  private var current: RuntimeInfo? { runtimes.first { $0.runtime == runtime } }
  private var reference: String { choice.reference }
  private var canSave: Bool {
    if reference.isEmpty { return false }
    if !enabled, reference == saved["image"] as? String { return true }
    return choice.verified == reference || tested == reference || images.contains { $0.reference == reference }
  }

  private var savedRuntime: String { saved["runtime"] as? String ?? "docker" }
  private var dirty: Bool {
    enabled != (saved["enabled"] as? Bool ?? false) || runtime != savedRuntime
      || reference != (saved["image"] as? String ?? "") || capacity != (saved["capacity"] as? Int ?? 3)
  }
  private var runtimeStatus: (text: String, color: Color) {
    guard let current else { return ("Checking…", .secondary) }
    if !current.supported { return ("Unsupported", .red) }
    if !current.installed { return ("Not installed", .orange) }
    return current.running ? ("Running", .green) : ("Not running", .orange)
  }

  var body: some View {
    Form {
      runtimeSection
      if loaded {
        executionSection
        imageSection
        storageSection
      }
    }
    .formStyle(.grouped)
    .activity($state)
    .task { await loadAll() }

    .onChange(of: [runtime, reference]) { _, _ in
      if tested != reference || runtime != saved["runtime"] as? String { digest = ""; tested = "" }
    }
    .sheet(isPresented: $managing) { localImages }
    .confirmationDialog(
      "Install Apple container?", isPresented: $installing, titleVisibility: .visible
    ) {
      Button("Download and Install") { installRuntime() }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("""
        AI Grader downloads Apple’s latest signed installer from GitHub (about 170 MB), \
        verifies Apple’s signature, and asks for your administrator password to install it.
        """)
    }
  }

  private var localImages: some View {
    NavigationStack {
      Form { imagesSection }
        .formStyle(.grouped)
        .navigationTitle("Local Images")
        .toolbar {
          ToolbarItem(placement: .confirmationAction) {
            Button("Done") { managing = false }
          }
        }
    }
    .sheetFrame(width: 600, height: 460)
    .activity($state)
    .sheet(isPresented: $pulling) {
      PullImageSheet(runtime: current?.name ?? runtime, images: images) { reference in
        try await pull(reference)
      }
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
    Section("Runtime") {
      Picker("Runtime", selection: Binding(get: { runtime }, set: { selected in
        runtime = selected
        images = []
        Task { await loadImages() }
      })) {
        ForEach(runtimes) { item in
          Text(item.name).tag(item.runtime).disabled(!item.supported)
        }
        if runtimes.isEmpty { Text("Docker").tag("docker") }
      }
      if let version = current?.version {
        LabeledContent("Version", value: version)
      }
      LabeledContent("Service status") {
        HStack(spacing: 8) {
          Label {
            Text(runtimeStatus.text)
          } icon: {
            Image(systemName: "circle.fill").foregroundStyle(runtimeStatus.color).imageScale(.small)
          }
          if let current, current.installable == true {
            Button("Install…") { installing = true }
          }
          if let current, current.runtime == "container", current.installed, !current.running {
            Button("Start Service") { startRuntime() }
          }
          Button("Refresh", systemImage: "arrow.clockwise") {
            Task { await refreshStatuses() }
          }
          .labelStyle(.iconOnly)
          .buttonStyle(.borderless)
          .help("Refresh service and grading status")
        }
      }
      if let detail = current?.detail, !detail.isEmpty {
        Text(detail).font(.callout).foregroundStyle(.secondary)
      }
      gradingStatusRows
    }
  }

  private var executionSection: some View {
    Section("Execution") {
      Toggle(isOn: $enabled) {
        Text("Run student code in isolated containers")
        Text("Grading agents run submissions inside the grading image, never on this Mac.")
      }
      LabeledContent("Maximum containers") {
        HStack(spacing: 8) {
          Text("\(capacity)").monospacedDigit()
          Stepper("Maximum containers", value: $capacity, in: 1...16).labelsHidden()
        }
      }
    }
  }

  private var imageSection: some View {
    Section {
      GradingImagePicker(choice: $choice, images: images, download: testImage)
      if !digest.isEmpty, tested == reference {
        LabeledContent("Digest") {
          Text(digest).font(.caption.monospaced()).lineLimit(1).truncationMode(.middle)
            .textSelection(.enabled).help(digest)
        }
      }
    } header: {
      Text("Grading Image")
    }
  }

  private var storageSection: some View {
    Section {
      LabeledContent {
        Button("Manage…") { managing = true }
      } label: {
        Text("Local images")
        Text(images.isEmpty ? "No images in \(current?.name ?? runtime)"
          : "\(images.count) image\(images.count == 1 ? "" : "s") in \(current?.name ?? runtime)")
      }
    } footer: {
      HStack {
        Text("Applying downloads the selected version if it isn’t installed yet.")
        Spacer()
        Button("Revert") { revert() }.disabled(!dirty)
        Button("Apply") { save() }
          .primaryButtonStyle()
          .keyboardShortcut(.defaultAction)
          .disabled(!dirty || !canSave)
      }
    }
  }

  private func useImage(_ item: ContainerImage) {
    choice = GradingImageChoice(item.reference)
    managing = false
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
            Button("Use for Grading", systemImage: "checkmark.circle") { useImage(item) }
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
          Button("Use for Grading") { useImage(item) }
          Button("Remove…", role: .destructive) { removal = item }
        }
      }
    } header: {
      HStack {
        Text(current?.name ?? runtime)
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
}

private extension ContainerSettings {
  @ViewBuilder var gradingStatusRows: some View {
    LabeledContent("Grading status") {
      HStack(spacing: 8) {
        if let gradingStatus {
          Text(gradingStatus.label)
            .foregroundStyle(gradingStatus.admitting ? Color.green : Color.orange)
          if gradingStatus.phase == "blocked" {
            Button("Retry Recovery") { retryRecovery() }
          }
        } else {
          Text(gradingStatusError.isEmpty ? "Checking…" : "Unavailable")
            .foregroundStyle(.secondary)
        }
      }
    }
    if let gradingStatus, gradingStatus.phase != "warming", !gradingStatus.detail.isEmpty {
      if gradingStatus.phase == "blocked" {
        FormError(message: gradingStatus.detail)
      } else {
        Text(gradingStatus.detail).font(.callout).foregroundStyle(.secondary)
      }
    } else if !gradingStatusError.isEmpty {
      FormError(message: gradingStatusError)
    }
  }

  func loadAll() async {
    do {
      let diagnostics = try await api.object("/api/containers")
      updateGradingStatus(diagnostics)
      let settings = diagnostics["settings"] as? [String: Any] ?? [:]
      saved = settings
      runtime = settings["runtime"] as? String ?? "docker"
      enabled = settings["enabled"] as? Bool ?? false
      choice = GradingImageChoice(settings["image"] as? String ?? ImageReference.official)
      loaded = true
      capacity = settings["capacity"] as? Int ?? 3
      digest = diagnostics["digest"] as? String ?? ""
      tested = digest.isEmpty ? "" : reference
    } catch {
      gradingStatusError = error.localizedDescription
    }
    await refreshRuntime()
  }
  func updateGradingStatus(_ diagnostics: [String: Any]) {
    gradingStatus = GradingStatus(diagnostics)
    gradingStatusError = ""
  }
  func refreshStatuses() async {
    guard loaded else {
      await loadAll()
      return
    }
    async let grading: Void = refreshGradingStatus()
    await refreshRuntime()
    await grading
  }
  func refreshGradingStatus() async {
    do {
      updateGradingStatus(try await api.object("/api/containers"))
    } catch {
      gradingStatus = nil
      gradingStatusError = error.localizedDescription
    }
  }
  func retryRecovery() {
    run($state, "Recovering containers…") {
      do {
        let diagnostics = try await api.object(
          "/api/containers/retry", method: "POST", body: [:], timeout: 260)
        updateGradingStatus(diagnostics)
      } catch {
        await refreshGradingStatus()
        throw error
      }
      await refreshRuntime()
    }
  }
  func refreshRuntime() async {
    runtimes = (try? await api.decode("/api/containers/runtimes")) ?? []
    await loadImages()
  }
  func loadImages() async {
    imagesError = ""
    let target = runtime
    do {
      let result: [ContainerImage] = try await api.decode("/api/containers/images?runtime=\(target)")
      guard target == runtime else { return }
      images = result
    } catch {
      guard target == runtime else { return }
      images = []
      imagesError = current?.running == false
        ? (current?.detail ?? "The runtime is not running.") : error.localizedDescription
    }
  }
  func pull(_ reference: String) async throws {
    _ = try await api.object(
      "/api/containers/images/pull", method: "POST", body: ["runtime": runtime, "image": reference],
      timeout: 620)
    await loadImages()
  }
  func remove(_ item: ContainerImage) {
    run($state, "Removing \(item.reference)…") {
      _ = try await api.data(
        "/api/containers/images/remove", method: "POST",
        body: ["runtime": runtime, "image": item.reference])
      if item.reference == tested { tested = ""; digest = "" }
      await loadImages()
    }
  }
  func installRuntime() {
    run(
      $state, "Downloading and installing Apple container…",
      done: "Apple container installed. Start the service to use it."
    ) {
      runtimes = try JSONDecoder().decode(
        [RuntimeInfo].self,
        from: await api.data("/api/containers/runtimes/\(runtime)/install", method: "POST", timeout: 1260))
      await loadImages()
    }
  }
  func startRuntime() {
    run($state, "Starting \(current?.name ?? runtime)…") {
      runtimes = try JSONDecoder().decode(
        [RuntimeInfo].self,
        from: await api.data("/api/containers/runtimes/\(runtime)/start", method: "POST", timeout: 200))
      await loadImages()
    }
  }
  func revert() {
    let previous = runtime
    runtime = savedRuntime
    enabled = saved["enabled"] as? Bool ?? false
    capacity = saved["capacity"] as? Int ?? 3
    choice = GradingImageChoice(saved["image"] as? String ?? ImageReference.official)
    if previous != runtime {
      images = []
      Task { await loadImages() }
    }
  }
  var config: [String: Any] {
    ["enabled": enabled, "runtime": runtime, "image": reference, "capacity": capacity]
  }
  func testImage() {
    run($state, "Downloading \(reference)…") {
      let result = try await api.object(
        "/api/containers/pull", method: "POST", body: ["runtime": runtime, "image": reference],
        timeout: 620)
      digest = result["digest"] as? String ?? ""
      tested = reference
      await loadImages()
    }
  }
  func save() {
    run($state, enabled ? "Preparing grading image…" : "Saving container settings…",
      done: "Container settings saved") {
      if enabled {
        _ = try await api.object(
          "/api/containers/pull", method: "POST", body: ["runtime": runtime, "image": reference],
          timeout: 620)
        state.label = "Applying container settings…"
      }
      let diagnostics: [String: Any]
      do {
        diagnostics = try await api.object(
          "/api/containers/settings", method: "PUT", body: ["settings": config, "cancelActive": false],
          timeout: 300)
      } catch {
        await refreshGradingStatus()
        throw error
      }
      updateGradingStatus(diagnostics)
      saved = diagnostics["settings"] as? [String: Any] ?? config
      digest = diagnostics["digest"] as? String ?? ""
      tested = digest.isEmpty ? "" : reference
      await loadImages()
    }
  }
}

/// A dedicated sheet for pulling an image into the selected runtime.
private struct PullImageSheet: View {
  let runtime: String
  let images: [ContainerImage]
  let pull: (String) async throws -> Void
  @Environment(\.dismiss) private var dismiss
  @State private var choice = GradingImageChoice()
  @State private var busy = false
  @State private var error = ""
  private var reference: String { choice.reference }
  var body: some View {
    NavigationStack {
      Form {
        Section {
          GradingImagePicker(choice: $choice, images: images)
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
          Button("Pull", action: submit).disabled(reference.isEmpty)
        }
      }
    }
    .frame(minWidth: 550, idealWidth: 550, minHeight: 350, idealHeight: 350)
    .frame(maxHeight: .infinity)
    .disabled(busy)
    .overlay(alignment: .top) {
      if busy { StatusOverlay(text: "Pulling \(reference)…").padding(.top, 14) }
    }
  }
  private func submit() {
    guard !reference.isEmpty, !busy else { return }
    Task {
      busy = true
      error = ""
      defer { busy = false }
      do {
        try await pull(reference)
        dismiss()
      } catch { self.error = error.localizedDescription }
    }
  }
}
