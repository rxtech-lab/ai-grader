import GraderKit
import SwiftUI

// Shared Liquid Glass styling. The app deploys to macOS 14, so every glass API is
// gated and falls back to the closest material treatment on older systems.

extension View {
  /// A floating glass surface with a continuous rounded-rectangle shape.
  @ViewBuilder func glassSurface(cornerRadius: CGFloat = 18, interactive: Bool = false) -> some View {
    if #available(macOS 26, *) {
      glassEffect(
        interactive ? .regular.interactive() : .regular,
        in: .rect(cornerRadius: cornerRadius, style: .continuous))
    } else {
      background(
        .regularMaterial, in: RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
      )
      .overlay(
        RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
          .strokeBorder(.separator.opacity(0.6), lineWidth: 0.5)
      )
      .shadow(color: .black.opacity(0.12), radius: 12, y: 4)
    }
  }

  /// A floating glass capsule, used for compact control bars and status pills.
  @ViewBuilder func glassCapsule(tint: Color? = nil) -> some View {
    if #available(macOS 26, *) {
      glassEffect(tint.map { .regular.tint($0.opacity(0.35)) } ?? .regular, in: .capsule)
    } else {
      background(.regularMaterial, in: Capsule())
        .overlay(Capsule().strokeBorder(.separator.opacity(0.6), lineWidth: 0.5))
        .shadow(color: .black.opacity(0.12), radius: 10, y: 3)
    }
  }

  /// The primary call to action: prominent glass on macOS 26, bordered prominent before.
  @ViewBuilder func primaryButtonStyle() -> some View {
    if #available(macOS 26, *) {
      buttonStyle(.glassProminent)
    } else {
      buttonStyle(.borderedProminent)
    }
  }

  /// A secondary action rendered as clear glass.
  @ViewBuilder func secondaryButtonStyle() -> some View {
    if #available(macOS 26, *) {
      buttonStyle(.glass)
    } else {
      buttonStyle(.bordered)
    }
  }

  /// Gives a sheet a full-height layout so its navigation title keeps the standard height.
  func sheetFrame(width: CGFloat = 560, height: CGFloat = 620) -> some View {
    frame(minWidth: width, idealWidth: width, minHeight: height, idealHeight: height)
      .frame(maxHeight: .infinity)
  }
}

/// Groups adjacent glass shapes so they blend and morph together on macOS 26.
struct GlassGroup<Content: View>: View {
  var spacing: CGFloat = 8
  @ViewBuilder var content: Content
  var body: some View {
    if #available(macOS 26, *) {
      GlassEffectContainer(spacing: spacing) { content }
    } else {
      content
    }
  }
}

/// The floating progress HUD shown for any in-flight action.
struct StatusOverlay: View {
  let text: String
  var body: some View {
    HStack(spacing: 12) {
      ProgressView().controlSize(.small)
      Text(text).font(.callout.weight(.medium))
    }
    .padding(.horizontal, 20).padding(.vertical, 12)
    .glassCapsule()
    .transition(.move(edge: .top).combined(with: .opacity))
    .accessibilityElement(children: .combine)
  }
}

/// A large, centered hero used by the launch, unlock, and empty states.
struct HeroCard<Actions: View>: View {
  let symbol: String
  var tint: Color = .accentColor
  let title: String
  var message: String?
  var showsProgress = false
  @ViewBuilder var actions: Actions
  var body: some View {
    VStack(spacing: 22) {
      ZStack {
        Circle().fill(tint.gradient.opacity(0.18)).frame(width: 96, height: 96)
        if showsProgress {
          ProgressView().controlSize(.large)
        } else {
          Image(systemName: symbol)
            .font(.system(size: 40, weight: .medium))
            .foregroundStyle(tint.gradient)
            .symbolRenderingMode(.hierarchical)
        }
      }
      VStack(spacing: 8) {
        Text(title).font(.title.weight(.semibold))
        if let message, !message.isEmpty {
          Text(message).font(.body).foregroundStyle(.secondary)
            .multilineTextAlignment(.center).textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
        }
      }
      VStack(spacing: 10) { actions }.controlSize(.large)
    }
    .padding(40)
    .frame(width: 420)
    .glassSurface(cornerRadius: 28)
  }
}

/// Monogram avatar for a student or group row.
struct Monogram: View {
  let name: String
  var group = false
  var size: CGFloat = 30
  private var initials: String {
    let parts = name.split(separator: " ").prefix(2)
    let letters = parts.compactMap(\.first).map(String.init).joined()
    return letters.isEmpty ? "?" : letters.uppercased()
  }
  private var hue: Double {
    Double(name.unicodeScalars.reduce(0) { ($0 &* 31 &+ Int($1.value)) & 0xFFFF } % 360) / 360
  }
  var body: some View {
    ZStack {
      Circle().fill(
        LinearGradient(
          colors: [
            Color(hue: hue, saturation: 0.45, brightness: 0.85),
            Color(hue: hue, saturation: 0.6, brightness: 0.65)
          ], startPoint: .top, endPoint: .bottom))
      if group {
        Image(systemName: "person.2.fill").font(.system(size: size * 0.4)).foregroundStyle(.white)
      } else {
        Text(initials).font(.system(size: size * 0.38, weight: .semibold, design: .rounded))
          .foregroundStyle(.white)
      }
    }
    .frame(width: size, height: size)
    .accessibilityHidden(true)
  }
}

/// The grading state of one row, derived from the review session.
enum RowStatus {
  case none, pending, grading, graded(Double, Double), partial, failed
  init(review: Review, row: Row, displayTotal: Double?) {
    let record = review.record(row)
    if let job = review.jobs[row.queue], job.active {
      self = .grading
    } else if review.jobs[row.queue]?.status == "error" {
      self = .failed
    } else if record?.complete == true, let homework = review.session?.homework {
      let scores = ReviewScores(
        review.gradesByIndex(row).mapValues(\.score), homework: homework, displayTotal: displayTotal,
        adjustment: record?.adjustment ?? 0)
      self = .graded(scores.final, scores.total)
    } else if !review.grades(row).isEmpty {
      self = .partial
    } else if row.queue >= 0 {
      self = .pending
    } else {
      self = .none
    }
  }
}

struct StatusBadge: View {
  let status: RowStatus
  var body: some View {
    switch status {
    case .none:
      Text("No submission").font(.caption2).foregroundStyle(.tertiary)
    case .pending:
      Image(systemName: "circle.dashed").foregroundStyle(.secondary).help("To grade")
    case .grading:
      ProgressView().controlSize(.mini).help("Grading")
    case .graded(let score, let total):
      Text("\(score.formatted(.number.precision(.fractionLength(0...2))))/\(total.formatted())")
        .font(.caption.monospacedDigit().weight(.semibold))
        .padding(.horizontal, 7).padding(.vertical, 2)
        .background(.green.opacity(0.16), in: Capsule())
        .foregroundStyle(.green)
    case .partial:
      Image(systemName: "circle.lefthalf.filled").foregroundStyle(.orange).help("Partially graded")
    case .failed:
      Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red).help(
        "Grading failed")
    }
  }
}

/// A row in a grouped form that shows an inline error message.
struct FormError: View {
  let message: String
  var body: some View {
    if !message.isEmpty {
      Label {
        Text(message).textSelection(.enabled)
      } icon: {
        Image(systemName: "exclamationmark.octagon.fill")
      }
      .foregroundStyle(.red)
      .font(.callout)
    }
  }
}

/// Separates toolbar items into their own Liquid Glass groups on macOS 26 and later.
/// A flexible spacer also pushes later items to the trailing edge on earlier systems.
struct GlassToolbarSpacer: ToolbarContent {
  var flexible = false
  var body: some ToolbarContent {
    if #available(macOS 26, *) {
      ToolbarSpacer(flexible ? .flexible : .fixed)
    } else if flexible {
      ToolbarItem { Spacer() }
    }
  }
}
