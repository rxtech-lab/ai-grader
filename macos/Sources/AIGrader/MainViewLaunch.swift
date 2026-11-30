import AppKit
import GraderKit
import SwiftUI

extension MainView {
  var backdrop: some View {
    ZStack {
      Color(nsColor: .windowBackgroundColor)
      LinearGradient(
        colors: [.accentColor.opacity(0.22), .purple.opacity(0.12), .clear],
        startPoint: .topLeading, endPoint: .bottomTrailing)
      Circle().fill(.indigo.opacity(0.18)).frame(width: 520).blur(radius: 120)
        .offset(x: 260, y: 200)
    }
    .ignoresSafeArea()
  }

  var launchScreen: some View {
    ZStack {
      backdrop
      HeroCard(
        symbol: model.connectionEnded ? "exclamationmark.triangle.fill" : "graduationcap.fill",
        tint: model.connectionEnded ? .orange : .accentColor,
        title: model.connectionEnded ? "Service Stopped" : "AI Grader",
        message: model.status.isEmpty ? "Starting grading service…" : model.status,
        showsProgress: !model.connectionEnded
      ) {
        if model.connectionEnded {
          Button {
            model.start()
          } label: {
            Label("Restart Service", systemImage: "arrow.clockwise").frame(maxWidth: .infinity)
          }
          .primaryButtonStyle()
          .accessibilityLabel("Restart Service")
        }
      }
    }
  }

  var unlockScreen: some View {
    ZStack {
      backdrop
      HeroCard(
        symbol: model.state?.unlocked == true ? "cylinder.split.1x2.fill" : "lock.shield.fill",
        title: model.state?.state ?? "Connecting",
        message: model.state?.unlocked == true
          ? "Choose a gradebook database to continue."
          : "Unlock your gradebook with your passkey.",
        showsProgress: model.waiting
      ) {
        if let error = model.unlockError {
          Label(error, systemImage: "exclamationmark.circle.fill")
            .font(.callout).foregroundStyle(.red)
            .textSelection(.enabled)
            .accessibilityIdentifier("handoff-error")
        }
        if model.waiting {
          Text("Waiting for your browser").font(.callout).foregroundStyle(.secondary)
          Button("Cancel Unlock") { model.cancelUnlock() }.secondaryButtonStyle()
        } else {
          Button {
            if model.state?.unlocked == true { model.sheet = .database } else { model.unlock() }
          } label: {
            Label(
              model.state?.unlocked == true ? "Choose Database…" : "Continue with Passkey",
              systemImage: model.state?.unlocked == true ? "cylinder" : "person.badge.key.fill"
            )
            .frame(maxWidth: .infinity)
          }
          .primaryButtonStyle()
          .keyboardShortcut(.defaultAction)
          .accessibilityIdentifier("unlock-gradebook")
          Button {
            model.sheet = .database
          } label: {
            Text("Database Settings…").frame(maxWidth: .infinity)
          }
          .secondaryButtonStyle()
        }
      }
    }
  }

}
