import AppKit
import SwiftUI

/// The "What’s New" sheet shown once per build and from the sidebar menu.
struct ReleaseNotesView: View {
  let onContinue: () -> Void
  @State private var notes: AttributedString?

  private static let placeholder = "No release notes were published for this build."

  private var version: String {
    Bundle.main.object(forInfoDictionaryKey: "GraderVersion") as? String ?? "development"
  }
  private var build: String {
    Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
  }

  var body: some View {
    VStack(spacing: 0) {
      header
      Divider()
      content
      Divider()
      footer
    }
    .background(alignment: .top) {
      LinearGradient(
        colors: [Color.accentColor.opacity(0.18), .clear],
        startPoint: .top, endPoint: .bottom
      )
      .frame(height: 220)
      .ignoresSafeArea()
    }
    .task { notes = Self.loadNotes() }
  }

  private var header: some View {
    VStack(spacing: 10) {
      Image(nsImage: NSApp.applicationIconImage)
        .resizable()
        .interpolation(.high)
        .frame(width: 76, height: 76)
        .shadow(color: .black.opacity(0.2), radius: 8, y: 4)
        .accessibilityHidden(true)
      Text("What’s New in AI Grader")
        .font(.title2.weight(.semibold))
      HStack(spacing: 6) {
        Text("Version \(version)")
        Text("·").foregroundStyle(.tertiary)
        Text("Build \(build)")
      }
      .font(.callout.monospacedDigit())
      .foregroundStyle(.secondary)
      .padding(.horizontal, 12)
      .padding(.vertical, 4)
      .glassCapsule()
    }
    .frame(maxWidth: .infinity)
    .padding(.top, 28)
    .padding(.bottom, 20)
    .accessibilityElement(children: .combine)
  }

  @ViewBuilder private var content: some View {
    if let notes {
      ScrollView {
        Text(notes)
          .font(.body)
          .lineSpacing(3)
          .textSelection(.enabled)
          .frame(maxWidth: .infinity, alignment: .leading)
          .padding(.horizontal, 28)
          .padding(.vertical, 20)
      }
      .frame(maxHeight: .infinity)
    } else {
      ContentUnavailableView {
        Label("You’re All Set", systemImage: "sparkles")
      } description: {
        Text("This build doesn’t include release notes. Enjoy the latest improvements and fixes.")
      }
      .frame(maxHeight: .infinity)
    }
  }

  private var footer: some View {
    HStack {
      if let url = URL(string: "https://github.com/rxtech-lab/ai-grader/releases") {
        Link(destination: url) {
          Label("All Releases", systemImage: "arrow.up.right.square")
        }
        .buttonStyle(.link)
      }
      Spacer()
      Button(action: onContinue) {
        Text("Continue").frame(minWidth: 96)
      }
      .controlSize(.large)
      .primaryButtonStyle()
      .keyboardShortcut(.defaultAction)
    }
    .padding(.horizontal, 24)
    .padding(.vertical, 16)
  }

  /// Reads the bundled `Credits.html` and maps its HTML formatting onto SwiftUI fonts so
  /// headings, emphasis, code, and links keep their meaning while using system text styles.
  private static func loadNotes() -> AttributedString? {
    guard let url = Bundle.main.url(forResource: "Credits", withExtension: "html"),
      let html = try? NSAttributedString(
        url: url, options: [.documentType: NSAttributedString.DocumentType.html],
        documentAttributes: nil)
    else { return nil }
    let plain = html.string.trimmingCharacters(in: .whitespacesAndNewlines)
    if plain.isEmpty || plain == placeholder { return nil }

    let trimmed = html.attributedSubstring(from: (html.string as NSString).range(of: plain))
    var result = AttributedString()
    trimmed.enumerateAttributes(in: NSRange(location: 0, length: trimmed.length)) { attrs, range, _ in
      var run = AttributedString(trimmed.attributedSubstring(from: range).string)
      if let font = attrs[.font] as? NSFont {
        let traits = font.fontDescriptor.symbolicTraits
        var swiftFont: Font
        switch font.pointSize {
        case 20...: swiftFont = .title2.weight(.semibold)
        case 16..<20: swiftFont = .title3.weight(.semibold)
        case 13.5..<16: swiftFont = .headline
        default: swiftFont = traits.contains(.monoSpace) ? .body.monospaced() : .body
        }
        if traits.contains(.bold) && font.pointSize < 13.5 { swiftFont = swiftFont.bold() }
        if traits.contains(.italic) { swiftFont = swiftFont.italic() }
        run.font = swiftFont
      }
      if let link = attrs[.link] as? URL ?? (attrs[.link] as? String).flatMap(URL.init(string:)) {
        run.link = link
      }
      result += run
    }
    return result
  }
}

#Preview {
  ReleaseNotesView {}.frame(width: 560, height: 620)
}
