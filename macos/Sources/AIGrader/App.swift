import AppKit
import GraderKit
import SwiftUI

#if canImport(Sparkle)
  import Sparkle
#endif

@main
enum Entry {
  static func main() {
    if CommandLine.arguments.contains("--build-info") {
      guard let executable = Bundle.main.url(forAuxiliaryExecutable: "grader-service") else {
        exit(1)
      }
      let child = Process()
      child.executableURL = executable
      child.arguments = ["--build-info"]
      do {
        try child.run()
        child.waitUntilExit()
        exit(child.terminationStatus)
      } catch { exit(1) }
    }
    NativeApp.main()
  }
}

@MainActor
final class Lifecycle: NSObject, NSApplicationDelegate, ObservableObject {
  let model = Workspace()
  @Published var updateStatus = ""
  private var checkingQuit = false
  private weak var mainWindow: NSWindow?
  #if canImport(Sparkle)
    var updater: SPUStandardUpdaterController?
  #endif
  func applicationDidFinishLaunching(_ notification: Notification) {
    if InspectorScrollLog.enabled { InspectorScrollLog.write("enabled timings=calls/maxMs") }
    mainWindow = NSApp.mainWindow
    NSApp.setActivationPolicy(.regular)
    NSApp.activate(ignoringOtherApps: true)
    #if canImport(Sparkle)
      if Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil {
        updater = SPUStandardUpdaterController(
          startingUpdater: true, updaterDelegate: self, userDriverDelegate: nil)
      }
    #endif
  }
  func checkUpdates() {
    #if canImport(Sparkle)
      updater?.checkForUpdates(nil)
    #endif
  }
  func applicationWillTerminate(_ notification: Notification) { model.stop() }
  func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
    guard let client = model.client else { return .terminateNow }
    if checkingQuit { return .terminateLater }
    checkingQuit = true
    let window = sender.keyWindow ?? mainWindow
    Task {
      let state: [String: Bool]? = try? await client.get("/api/grading-active")
      var quit = true
      if state?["active"] == true {
        let alert = NSAlert()
        alert.messageText = "Stop grading and quit?"
        alert.informativeText =
          "Completed scores are saved. Quitting stops the remaining grading jobs."
        alert.addButton(withTitle: "Continue Grading")
        alert.addButton(withTitle: "Stop and Quit")
        quit = alert.runModal() == .alertSecondButtonReturn
        if !quit { window?.makeKeyAndOrderFront(nil) }
      }
      checkingQuit = false
      sender.reply(toApplicationShouldTerminate: quit)
    }
    return .terminateLater
  }
  func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
}
#if canImport(Sparkle)
  extension Lifecycle: SPUUpdaterDelegate {
    func updater(_ updater: SPUUpdater, didFindValidUpdate item: SUAppcastItem) {
      updateStatus = "Update available"
    }
    func updaterDidNotFindUpdate(_ updater: SPUUpdater) { updateStatus = "Up to date" }
    func updater(_ updater: SPUUpdater, didAbortWithError error: Error) {
      updateStatus = error.localizedDescription
    }
    func updater(
      _ updater: SPUUpdater, shouldPostponeRelaunchForUpdate item: SUAppcastItem,
      untilInvokingBlock install: @escaping () -> Void
    ) -> Bool {
      Task {
        do {
          try await model.relaunch.prepare(model.options, for: item.versionString) {
            guard let client = self.model.client else { return self.model.connectionEnded }
            return (try? await client.canRelaunch()) == true
          }
          install()
        } catch { model.error = error.localizedDescription }
      }
      return true
    }
  }
#endif
struct StudentActions {
  var move: (Int) -> Void
  var inspector: () -> Void
  var grades: () -> Void
  var submission: () -> Void
  var grade: () -> Void
}
private struct ActionsKey: FocusedValueKey { typealias Value = StudentActions }
extension FocusedValues {
  var studentActions: StudentActions? {
    get { self[ActionsKey.self] }
    set { self[ActionsKey.self] = newValue }
  }
}

struct NativeApp: App {
  @NSApplicationDelegateAdaptor(Lifecycle.self) private var app
  var body: some Scene {
    Window("AI Grader", id: "grader") {
      MainView(model: app.model).environmentObject(app)
    }.defaultSize(width: 1220, height: 800)
      .windowToolbarStyle(.unified(showsTitle: false))
      .commands {
        CommandGroup(after: .appInfo) {
          Button("Check for Updates…") { app.checkUpdates() }
        }
        StudentCommands()
      }
    WindowGroup("Assistant", id: "assistant", for: Editor.self) { _ in
      AssistantWindow(model: app.model)
        .environmentObject(app)
    }
    .windowStyle(.hiddenTitleBar)
    .defaultSize(width: 720, height: 760)
    Settings { SettingsView(model: app.model).environmentObject(app) }
      .windowStyle(.hiddenTitleBar)
  }
}

private struct AssistantWindow: View {
  @ObservedObject var model: Workspace

  var body: some View {
    EditorView(model: model, editor: .assistant, onAcknowledge: {})
      .id(model.generation)
  }
}

private struct StudentCommands: Commands {
  // Keep focus changes local to the menus. Observing these actions in NativeApp invalidates the window.
  @FocusedValue(\.studentActions) private var actions

  var body: some Commands {
    CommandMenu("Student") {
      Group {
        Button("Next Student") { actions?.move(1) }.keyboardShortcut(
          .downArrow, modifiers: [.option, .command])
        Button("Previous Student") { actions?.move(-1) }.keyboardShortcut(
          .upArrow, modifiers: [.option, .command])
        Divider()
        Button("Grade / Regrade") { actions?.grade() }
        Button("View Submissions") { actions?.submission() }
        Button("View Grades") { actions?.grades() }
      }.disabled(actions == nil)
    }
    CommandGroup(after: .sidebar) {
      Button("Show/Hide Grades") { actions?.inspector() }.keyboardShortcut(
        "i", modifiers: [.option, .command])
    }
  }
}
