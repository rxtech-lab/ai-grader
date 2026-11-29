import AppKit
import WebKit
#if canImport(Sparkle)
import Sparkle
#endif

// Launch one private service and accept bridge calls only from its exact origin
// and main frame. The service proves possession of our launch nonce before the
// web view receives any native capability.
final class Desktop: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKScriptMessageHandlerWithReply {
    private var window: NSWindow!
    private var view: WKWebView!
    private var service: Process?
    private let parentLifetime = Pipe()
    private var origin: URL?
    private let secret = UUID().uuidString + UUID().uuidString
    private let nonce = UUID().uuidString
    private var stopping = false
    private var updateAvailable = false
    private var lastUpdateCheck = Date.distantPast
    private let updateLaunch = UpdateLaunch(bundle: Bundle.main.bundleURL)
    private var launchOptions = ServiceLaunchOptions(arguments: [])
    #if canImport(Sparkle)
    private var updater: SPUStandardUpdaterController?
    private var updateMenuItem: NSMenuItem?
    #endif
    private var acknowledgment: String {
        let info = Bundle.main.infoDictionary ?? [:]
        return "AcknowledgedNotes.\(info["GraderVersion"] ?? "development").\(info["CFBundleVersion"] ?? "0")"
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        configureApplicationMenu()
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1180, height: 760),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "AI Grader"
        window.center()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        do { try launch() } catch { fail(error.localizedDescription) }
    }

    private func configureApplicationMenu() {
        let bar = NSApp.mainMenu ?? NSMenu()
        let menu: NSMenu
        if let existing = bar.items.first?.submenu { menu = existing }
        else {
            menu = NSMenu(title: "AI Grader")
            let app = NSMenuItem()
            app.submenu = menu
            bar.insertItem(app, at: 0)
        }
        let about = menu.items.first(where: { $0.action == #selector(NSApplication.orderFrontStandardAboutPanel(_:)) }) ?? NSMenuItem()
        about.title = "About AI Grader"
        about.target = self
        about.action = #selector(showAbout(_:))
        if about.menu == nil { menu.insertItem(about, at: 0) }
        #if canImport(Sparkle)
        if Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil {
            let item = NSMenuItem(title: "Check for Updates…", action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.insertItem(item, at: menu.index(of: about) + 1)
            updateMenuItem = item
        }
        #endif
        if !menu.items.contains(where: { $0.action == #selector(NSApplication.terminate(_:)) }) {
            menu.addItem(.separator())
            menu.addItem(withTitle: "Quit AI Grader", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q").target = NSApp
        }
        NSApp.mainMenu = bar
    }

    @objc private func showAbout(_ sender: Any?) {
        // Use the same offline build record as the web About dialog. Opening the
        // native panel leaves any connection draft in the main window in place.
        guard let executable = Bundle.main.url(forAuxiliaryExecutable: "grader-service") else {
            NSApp.orderFrontStandardAboutPanel(sender); return
        }
        DispatchQueue.global().async {
            struct Build: Decodable { let version, notes: String }
            let process = Process(), pipe = Pipe()
            process.executableURL = executable
            process.arguments = ["--build-info"]
            process.standardOutput = pipe
            var record: Build?
            if (try? process.run()) != nil {
                let data = pipe.fileHandleForReading.readDataToEndOfFile()
                process.waitUntilExit()
                if process.terminationStatus == 0 { record = try? JSONDecoder().decode(Build.self, from: data) }
            }
            let build = record
            DispatchQueue.main.async {
                var options: [NSApplication.AboutPanelOptionKey: Any] = [:]
                if let build {
                    options[.applicationVersion] = build.version
                    if !build.notes.isEmpty {
                        options[.credits] = (try? NSAttributedString(markdown: build.notes)) ?? NSAttributedString(string: build.notes)
                    }
                }
                NSApp.orderFrontStandardAboutPanel(options: options)
            }
        }
    }

    private func launch() throws {
        let p = Process(), pipe = Pipe()
        guard let path = Bundle.main.url(forAuxiliaryExecutable: "grader-service") else {
            throw CocoaError(.fileNoSuchFile)
        }
        let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? ""
        launchOptions = try updateLaunch.consume(for: build, arguments: ProcessInfo.processInfo.arguments)
        p.executableURL = path
        var flags = ["--addr", launchOptions.address ?? "127.0.0.1:0", "--no-open"]
        if let directory = launchOptions.directory { flags += ["--data-dir", directory] }
        p.arguments = flags
        if FileManager.default.currentDirectoryPath == "/" {
            let support = try FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
            var base = support.appendingPathComponent("AI Grader")
            if let i = flags.firstIndex(of: "--data-dir") { base = URL(fileURLWithPath: flags[i+1]) }
            try FileManager.default.createDirectory(at: base, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            let workspace = base.appendingPathComponent("Desktop Workspace")
            try FileManager.default.createDirectory(at: workspace, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            p.currentDirectoryURL = workspace
        }
        var environment = ProcessInfo.processInfo.environment
        // Finder launches with a system-only PATH. Include common install locations for Docker and grading CLIs.
        var paths = (environment["PATH"] ?? "/usr/bin:/bin:/usr/sbin:/sbin").split(separator: ":").map(String.init)
        for bin in ["/opt/homebrew/bin", "/usr/local/bin", "/Applications/Docker.app/Contents/Resources/bin",
                    FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".local/bin").path] where !paths.contains(bin) {
            paths.append(bin)
        }
        environment["PATH"] = paths.joined(separator: ":")
        environment["GRADER_DESKTOP_LAUNCH_TOKEN"] = secret
        p.environment = environment
        p.standardInput = parentLifetime
        p.standardOutput = pipe
        service = p
        p.terminationHandler = { [weak self] child in
            DispatchQueue.main.async {
                guard let self, !self.stopping else { return }
                self.fail("The local grading service stopped (exit \(child.terminationStatus)).")
            }
        }
        try p.run()
        try? parentLifetime.fileHandleForReading.close()
        DispatchQueue.global().async {
            var buffer = Data()
            while buffer.count < 4096 {
                let part = pipe.fileHandleForReading.availableData
                if part.isEmpty { return }
                buffer.append(part)
                guard let lineEnd = buffer.firstIndex(of: 10) else { continue }
                let line = String(decoding: buffer[..<lineEnd], as: UTF8.self)
                let fields = line.split(separator: " ")
                guard fields.count == 3, fields[0] == "GRADER_DESKTOP", fields[1] == self.secret,
                      let url = URL(string: String(fields[2])), url.scheme == "http", url.host == "localhost",
                      url.port != nil, url.path.isEmpty || url.path == "/" else {
                    DispatchQueue.main.async { self.fail("Could not authenticate the local grading service.") }
                    return
                }
                DispatchQueue.main.async { self.load(url) }
                return
            }
        }
    }

    private func load(_ url: URL) {
        origin = url
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        let controller = config.userContentController
        controller.addScriptMessageHandler(self, contentWorld: .page, name: "grader")
        let js = """
        if (location.origin === '\(url.absoluteString.trimmingCharacters(in: CharacterSet(charactersIn: "/")))') {
          const call = (action, value) => window.webkit.messageHandlers.grader.postMessage({nonce:'\(nonce)', action, value});
          Object.defineProperty(window,'graderDesktop',{value:Object.freeze({
            session:()=>call('session'), handoff:url=>call('handoff',url), pickSQLite:create=>call('file',create),
            update:()=>call('update'), checkForUpdates:()=>call('checkForUpdates'), about:()=>call('about'), acknowledge:()=>call('acknowledge')})});
        }
        """
        controller.addUserScript(WKUserScript(source: js, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        view = WKWebView(frame: .zero, configuration: config)
        view.navigationDelegate = self
        window.contentView = view
        view.load(URLRequest(url: url))
        #if canImport(Sparkle)
        if Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil {
            updater = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: self, userDriverDelegate: nil)
            updateMenuItem?.target = updater
            updateMenuItem?.action = #selector(SPUStandardUpdaterController.checkForUpdates(_:))
        }
        #endif
    }

    private func sameOrigin(_ url: URL?) -> Bool {
        guard let url, let origin else { return false }
        return url.scheme == origin.scheme && url.host == origin.host && url.port == origin.port && url.user == nil && url.password == nil
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        if navigationAction.navigationType == .linkActivated, navigationAction.targetFrame == nil,
           navigationAction.sourceFrame.isMainFrame, sameOrigin(navigationAction.sourceFrame.request.url),
           let url = navigationAction.request.url, let scheme = url.scheme, ["https", "http"].contains(scheme),
           url.host != nil, url.user == nil, url.password == nil, !sameOrigin(url) {
            NSWorkspace.shared.open(url)
        }
        decisionHandler(sameOrigin(navigationAction.request.url) ? .allow : .cancel)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler reply: @escaping (Any?, String?) -> Void) {
        guard message.frameInfo.isMainFrame, sameOrigin(message.frameInfo.request.url), message.webView === view,
              message.frameInfo.request.url?.path.hasPrefix("/api/") == false,
              let data = message.body as? [String: Any], data["nonce"] as? String == nonce else {
            reply(nil, "Unauthorized desktop request."); return
        }
        switch data["action"] as? String {
        case "session": reply(secret, nil)
        case "about":
            var checkSupported = false, canCheck = false
            #if canImport(Sparkle)
            if let engine = updater?.updater, engine.canCheckForUpdates, Date().timeIntervalSince(lastUpdateCheck) > 300 {
                lastUpdateCheck = Date()
                engine.checkForUpdateInformation()
            }
            checkSupported = updater != nil
            canCheck = updater?.updater.canCheckForUpdates == true
            #endif
            reply(["needsAcknowledgment": !UserDefaults.standard.bool(forKey: acknowledgment), "updateAvailable": updateAvailable,
                   "checkSupported": checkSupported, "canCheck": canCheck], nil)
        case "acknowledge":
            UserDefaults.standard.set(true, forKey: acknowledgment)
            reply(true, nil)
        case "checkForUpdates":
            #if canImport(Sparkle)
            guard let updater, updater.updater.canCheckForUpdates else { reply(nil, "An update check is currently unavailable."); return }
            updater.checkForUpdates(nil)
            reply(true, nil)
            #else
            reply(nil, "This build does not include the updater.")
            #endif
        case "update":
            #if canImport(Sparkle)
            if updateAvailable, let updater, updater.updater.canCheckForUpdates {
                updater.checkForUpdates(nil)
                reply(true, nil)
            } else { reply(nil, "No compatible verified update is available.") }
            #else
            reply(nil, "This build does not include the updater.")
            #endif
        case "handoff":
            guard let text = data["value"] as? String, let url = URL(string: text), sameOrigin(url),
                  url.path == "/passkey", url.query == nil, let ticket = url.fragment,
                  ticket.range(of: "^[A-Z2-7a-z0-9_-]{20,128}$", options: .regularExpression) != nil else {
                reply(nil, "Invalid passkey handoff."); return
            }
            if NSWorkspace.shared.open(url) { reply(true, nil) } else { reply(nil, "Could not open the system browser.") }
        case "file":
            let panel: NSSavePanel
            if data["value"] as? Bool == true { panel = NSSavePanel(); panel.nameFieldStringValue = "grader.db" }
            else { let open = NSOpenPanel(); open.canChooseDirectories = false; panel = open }
            panel.beginSheetModal(for: window) { status in reply(status == .OK ? panel.url?.path : nil, nil) }
        default: reply(nil, "This action is unavailable.")
        }
    }

    private func fail(_ reason: String) {
        guard !stopping else { return }
        stopping = true
        let alert = NSAlert()
        alert.messageText = "Could not open AI Grader"
        alert.informativeText = reason
        alert.runModal()
        NSApp.terminate(nil)
    }

    func applicationWillTerminate(_ notification: Notification) {
        stopping = true
        if let service, service.isRunning { service.terminate(); service.waitUntilExit() }
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
}
#if canImport(Sparkle)
extension Desktop: SPUUpdaterDelegate {
    func updater(_ updater: SPUUpdater, didFindValidUpdate item: SUAppcastItem) { updateAvailable = true }
    func updaterDidNotFindUpdate(_ updater: SPUUpdater) { updateAvailable = false }
    func updater(_ updater: SPUUpdater, didAbortWithError error: Error) { updateAvailable = false }
    func updater(_ updater: SPUUpdater, shouldPostponeRelaunchForUpdate item: SUAppcastItem,
                 untilInvokingBlock installHandler: @escaping () -> Void) -> Bool {
        waitForGrading {
            do {
                try self.updateLaunch.stage(self.launchOptions, for: item.versionString)
                installHandler()
            } catch {
                self.fail("Could not preserve the launch settings for this update. \(error.localizedDescription)")
            }
        }
        return true
    }
    private func waitForGrading(_ install: @escaping () -> Void) {
        guard let origin, !stopping else { return }
        var request = URLRequest(url: origin.appendingPathComponent("api/desktop/prepare-relaunch"))
        request.httpMethod = "POST"
        request.timeoutInterval = 3
        request.setValue(origin.absoluteString, forHTTPHeaderField: "Origin")
        request.setValue(secret, forHTTPHeaderField: "X-Grader-Desktop")
        URLSession.shared.dataTask(with: request) { data, response, _ in
            DispatchQueue.main.async {
                if (response as? HTTPURLResponse)?.statusCode == 200, let data,
                   let result = try? JSONDecoder().decode([String:Bool].self, from: data), result["ready"] == true {
                    install()
                } else {
                    DispatchQueue.main.asyncAfter(deadline: .now()+1) { self.waitForGrading(install) }
                }
            }
        }.resume()
    }
}
#endif

if CommandLine.arguments.contains("--build-info") {
    guard let url = Bundle.main.url(forAuxiliaryExecutable: "grader-service") else { exit(1) }
    let process = Process()
    process.executableURL = url
    process.arguments = ["--build-info"]
    do { try process.run(); process.waitUntilExit(); exit(process.terminationStatus) } catch { exit(1) }
}
let app = NSApplication.shared
let delegate = Desktop()
app.setActivationPolicy(.regular)
app.delegate = delegate
app.run()
