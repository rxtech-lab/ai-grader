import AppKit
import GraderKit
import SwiftUI

struct GitHubSettings: View {
  @ObservedObject var model: Workspace
  @State private var status: Status?
  @State private var device: Device?
  @State private var activity = Activity()
  @State private var disconnecting = false
  @State private var loadError = ""

  private struct Status: Decodable {
    let configured, unlocked: Bool
    let login, source: String?
  }

  private struct Device: Decodable, Identifiable {
    let id, userCode: String
    let url: URL
    let retryIn: Int
  }

  private struct Check: Decodable {
    let login: String?
    let retryIn: Int?
  }

  private var api: SettingsAPI { SettingsAPI(model: model) }

  var body: some View {
    Form {
      Section {
        if let status {
          LabeledContent("Connection", value: status.login.map { "@" + $0 }
            ?? (status.source == "environment" ? "Launch environment" : "Not connected"))
          if status.login != nil {
            Button("Disconnect GitHub…") { disconnecting = true }
          } else {
            Button("Connect GitHub…") {
              run($activity, "Starting GitHub sign-in…") {
                device = try await api.decode("/api/github/device", method: "POST")
              }
            }
            .disabled(!status.configured || !status.unlocked)
            if !status.configured {
              Text("Set GRADER_GITHUB_CLIENT_ID to enable browser sign-in.")
                .foregroundStyle(.secondary)
            } else if !status.unlocked {
              Text("Unlock saved connections to connect GitHub.").foregroundStyle(.secondary)
            }
          }
        } else if loadError.isEmpty {
          ProgressView()
        } else {
          Text(loadError).foregroundStyle(.secondary)
          Button("Retry") { Task { await reload() } }
        }
      } header: {
        Text("GitHub")
      } footer: {
        Text("Use your GitHub account’s API quota when grading public repositories. "
          + "The grading service downloads source for the offline container.")
      }
    }
    .formStyle(.grouped)
    .task(id: model.client.map(ObjectIdentifier.init)) {
      if model.client != nil {
        await reload()
      } else {
        status = nil
        loadError = ""
      }
    }
    .activity($activity)
    .confirmationDialog("Disconnect GitHub?", isPresented: $disconnecting) {
      Button("Disconnect", role: .destructive) {
        run($activity, "Disconnecting GitHub…") {
          status = try await api.decode("/api/github", method: "DELETE")
        }
      }
      Button("Cancel", role: .cancel) {}
    } message: {
      Text("This removes the saved GitHub connection from AI Grader.")
    }
    .sheet(item: $device) { code in
      signInSheet(code)
    }
  }

  private func signInSheet(_ code: Device) -> some View {
    VStack(alignment: .leading, spacing: 16) {
      Text("Connect GitHub").font(.title2.weight(.semibold))
      Text("Open GitHub and enter this code to authorize AI Grader.")
      HStack {
        Text(code.userCode).font(.title.monospaced()).textSelection(.enabled)
        Button("Copy Code", systemImage: "doc.on.doc") {
          NSPasteboard.general.clearContents()
          NSPasteboard.general.setString(code.userCode, forType: .string)
        }
        .labelStyle(.iconOnly)
        .buttonStyle(.borderless)
      }
      HStack(spacing: 8) {
        ProgressView().controlSize(.small)
        Text("Waiting for GitHub…").foregroundStyle(.secondary)
      }
      Spacer()
      HStack {
        Button("Cancel", role: .cancel) { device = nil }
        Spacer()
        Button("Open GitHub") { NSWorkspace.shared.open(code.url) }
          .primaryButtonStyle()
      }
    }
    .padding(24)
    .sheetFrame(width: 430, height: 265)
    .task { await poll(code) }
    .onDisappear {
      Task { _ = try? await api.data("/api/github/device/cancel", method: "POST", body: ["id": code.id]) }
    }
  }

  private func reload() async {
    do {
      loadError = ""
      let next: Status = try await api.decode("/api/github")
      if !Task.isCancelled { status = next }
    } catch {
      if !Task.isCancelled { loadError = error.localizedDescription }
    }
  }

  private func poll(_ code: Device) async {
    var wait = code.retryIn
    do {
      while !Task.isCancelled {
        try await Task.sleep(for: .seconds(max(1, wait)))
        let check: Check = try await api.decode("/api/github/device/check", method: "POST", body: ["id": code.id])
        if check.login != nil {
          await reload()
          device = nil
          return
        }
        wait = check.retryIn ?? 5
      }
    } catch {
      if !Task.isCancelled {
        device = nil
        activity.alert = error.localizedDescription
      }
    }
  }
}
