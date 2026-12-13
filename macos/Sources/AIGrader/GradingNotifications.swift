import AppKit
import GraderKit
import UserNotifications

@MainActor
final class GradingNotifier: NSObject, ObservableObject {
  static let enabledKey = "notifications.gradingComplete"

  @Published var enabled: Bool {
    didSet {
      UserDefaults.standard.set(enabled, forKey: Self.enabledKey)
    }
  }
  @Published private(set) var authorizationStatus: UNAuthorizationStatus = .notDetermined
  var onOpenTarget: ((GradingNotificationTarget) -> Void)?

  private var available: Bool {
    Bundle.main.bundleURL.pathExtension == "app" && Bundle.main.bundleIdentifier != nil
  }

  override init() {
    if UserDefaults.standard.object(forKey: Self.enabledKey) == nil {
      enabled = true
    } else {
      enabled = UserDefaults.standard.bool(forKey: Self.enabledKey)
    }
    super.init()
    if available {
      let center = UNUserNotificationCenter.current()
      center.delegate = self
      Task { await refreshStatus() }
    }
  }

  func refreshStatus() async {
    guard available else { return }
    let settings = await UNUserNotificationCenter.current().notificationSettings()
    authorizationStatus = settings.authorizationStatus
  }

  @discardableResult
  func requestAuthorizationIfNeeded() async -> Bool {
    guard enabled, available else { return false }
    let center = UNUserNotificationCenter.current()
    let settings = await center.notificationSettings()
    authorizationStatus = settings.authorizationStatus
    switch settings.authorizationStatus {
    case .authorized, .provisional:
      return true
    case .notDetermined:
      let granted = (try? await center.requestAuthorization(options: [.alert, .sound])) ?? false
      let updated = await center.notificationSettings()
      authorizationStatus = updated.authorizationStatus
      return granted
    default:
      return false
    }
  }

  func notify(_ event: GradingCompletionEvent) {
    guard enabled, available else { return }
    Task {
      guard await requestAuthorizationIfNeeded() else { return }
      let content = UNMutableNotificationContent()
      content.title = event.title
      if let label = event.classLabel, !label.isEmpty {
        content.subtitle = label
      }
      content.body = event.body
      content.sound = .default
      content.userInfo = event.target.userInfo
      let request = UNNotificationRequest(
        identifier: "grading-complete-\(event.id)", content: content, trigger: nil)
      try? await UNUserNotificationCenter.current().add(request)
    }
  }

  func openSystemSettings() {
    if let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") {
      NSWorkspace.shared.open(url)
    }
  }
}

extension GradingNotifier: UNUserNotificationCenterDelegate {
  nonisolated func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    willPresent notification: UNNotification
  ) async -> UNNotificationPresentationOptions {
    [.banner, .list, .sound]
  }

  nonisolated func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    didReceive response: UNNotificationResponse
  ) async {
    guard let target = GradingNotificationTarget(
      userInfo: response.notification.request.content.userInfo)
    else { return }
    await MainActor.run {
      self.onOpenTarget?(target)
    }
  }
}
