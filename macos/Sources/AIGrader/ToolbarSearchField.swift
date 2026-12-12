import AppKit
import SwiftUI

/// A native AppKit search field for column-scoped toolbars.
/// `.searchable` always lands at the window's trailing edge on macOS, which puts the student
/// search above the inspector. This field stays in the toolbar section of the column that owns it.
struct ToolbarSearchField: NSViewRepresentable {
  @Binding var text: String
  var prompt: String

  final class Coordinator: NSObject, NSSearchFieldDelegate {
    var text: Binding<String>
    init(text: Binding<String>) { self.text = text }
    func controlTextDidChange(_ notification: Notification) {
      guard let field = notification.object as? NSSearchField else { return }
      text.wrappedValue = field.stringValue
    }
    func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
      // Escape clears the query, matching Finder and Mail.
      guard selector == #selector(NSResponder.cancelOperation(_:)), let field = control as? NSSearchField,
        !field.stringValue.isEmpty
      else { return false }
      field.stringValue = ""
      text.wrappedValue = ""
      return true
    }
  }

  func makeCoordinator() -> Coordinator { Coordinator(text: $text) }

  /// Command-F focuses the field, as `.searchable` did, while its window is key and has no sheet.
  final class Field: NSSearchField {
    private var monitor: Any?
    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      if let monitor {
        NSEvent.removeMonitor(monitor)
        self.monitor = nil
      }
      guard window != nil else { return }
      monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
        guard let self, let window = self.window, event.window === window, window.attachedSheet == nil,
          self.isEnabled,
          event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command,
          event.charactersIgnoringModifiers?.lowercased() == "f"
        else { return event }
        window.makeFirstResponder(self)
        self.selectText(nil)
        return nil
      }
    }
    deinit { if let monitor { NSEvent.removeMonitor(monitor) } }
  }

  func makeNSView(context: Context) -> NSSearchField {
    let field = Field()
    field.delegate = context.coordinator
    field.sendsSearchStringImmediately = true
    field.placeholderString = prompt
    field.setAccessibilityLabel(prompt)
    field.stringValue = text
    return field
  }

  func updateNSView(_ field: NSSearchField, context: Context) {
    context.coordinator.text = $text
    field.placeholderString = prompt
    if field.stringValue != text { field.stringValue = text }
  }
}
