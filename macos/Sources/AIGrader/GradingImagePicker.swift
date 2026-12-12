import GraderKit
import SwiftUI

struct GradingImageChoice {
  var custom: Bool
  var input: String
  var version: String
  var verified = ""

  init(_ reference: String = ImageReference.official) {
    let image = ImageReference(reference)
    custom = image.name != ImageReference.official
    input = custom ? image.name : ""
    version = image.version
  }

  var image: ImageReference { ImageReference(custom ? input : ImageReference.official) }

  var reference: String {
    if image.name.hasPrefix("sha256:") { return image.name }
    guard !image.name.isEmpty, !version.isEmpty else { return "" }
    return image.reference(version)
  }
}

struct GradingImagePicker: View {
  @Binding var choice: GradingImageChoice
  let images: [ContainerImage]
  /// Downloads the selected reference. Shown in the status row when the image isn't installed.
  var download: (() -> Void)?
  @State private var registry: ImageRegistry?
  @State private var loadedName = ""
  @State private var versions: [String] = []
  @State private var error = ""
  @State private var activity = ""
  @State private var refresh = 0

  private var name: String { choice.image.name }
  private var reference: String { choice.reference }
  private var installed: Bool { images.contains { $0.reference == reference } }
  private var available: [String] {
    var tags = Set(loadedName == name ? versions : [])
    for item in images {
      let image = ImageReference(item.reference)
      if image.name == name { tags.insert(image.version) }
    }
    if !choice.version.isEmpty { tags.insert(choice.version) }
    tags.remove("")
    return ImageRegistry.sorted(tags)
  }

  var body: some View {
    Picker("Source", selection: Binding(get: { choice.custom }, set: { custom in
      choice.custom = custom
      choice.version = choice.image.version
    })) {
      Text("Official image").tag(false)
      Text("Custom image").tag(true)
    }
    if choice.custom {
      TextField("Image", text: Binding(get: { choice.input }, set: { text in
        choice.input = text
        choice.version = choice.image.version
      }), prompt: Text("alpine or ghcr.io/owner/image"))
      .autocorrectionDisabled()
      .onSubmit { retry() }
    } else {
      LabeledContent("Image") {
        Text(ImageReference.official).textSelection(.enabled)
      }
    }
    if name.hasPrefix("sha256:") {
      LabeledContent("Version", value: "Local digest")
    } else {
      let tags = available
      Picker("Version", selection: Binding(get: { choice.version }, set: { tag in
        if choice.custom { choice.input = name }
        choice.version = tag
      })) {
        if choice.version.isEmpty { Text("Select version").tag("") }
        ForEach(tags, id: \.self) { tag in Text(tag).tag(tag) }
      }
      .disabled(tags.isEmpty)
    }
    LabeledContent("Status") {
      HStack(spacing: 8) {
        status
        if let download, !installed, !reference.isEmpty, activity.isEmpty {
          Button("Download", action: download)
        }
        Button("Refresh versions", systemImage: "arrow.clockwise") { retry() }
          .labelStyle(.iconOnly).buttonStyle(.borderless)
          .disabled(!activity.isEmpty || name.isEmpty)
          .help("Refresh image versions")
      }
    }
    .task(id: [name, choice.version, String(refresh)]) { await lookup() }
    if !installed, !error.isEmpty { FormError(message: error) }
  }

  @ViewBuilder private var status: some View {
    if !activity.isEmpty {
      Label {
        Text(activity)
      } icon: {
        ProgressView().controlSize(.mini)
      }
    } else if installed {
      Label("Installed", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
    } else if !reference.isEmpty && choice.verified == reference {
      Label("Available to download", systemImage: "arrow.down.circle")
    } else if reference.isEmpty {
      Text("Choose an image and version")
    } else {
      Text("Not installed")
    }
  }

  private func retry() {
    loadedName = ""
    refresh += 1
  }

  private func lookup() async {
    let repository = name
    let tag = choice.version
    error = ""
    activity = ""
    choice.verified = ""
    guard !repository.isEmpty, !repository.hasPrefix("sha256:") else { return }
    if repository == "ai-grader-runner", tag == "local" {
      error = "Build the local runner or choose the official image."
      return
    }
    do {
      if loadedName != repository {
        activity = "Fetching versions…"
        if choice.custom { try await Task.sleep(for: .milliseconds(500)) }
        var client = try ImageRegistry(name: repository)
        let tags = try await client.versions()
        try Task.checkCancellation()
        guard name == repository else { return }
        registry = client
        versions = tags
        loadedName = repository
      }
      if tag.isEmpty {
        // Selecting the default restarts this task with the selected tag.
        choice.version = versions.first ?? ""
        return
      }
      guard var client = registry else { return }
      activity = "Verifying…"
      try await client.verify(tag)
      try Task.checkCancellation()
      guard name == repository, choice.version == tag else { return }
      choice.verified = reference
    } catch {
      guard !Task.isCancelled, name == repository, choice.version == tag else { return }
      self.error = error.localizedDescription
    }
    activity = ""
  }
}
