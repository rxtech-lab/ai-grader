import ApplicationServices
import AppKit
import Foundation

// Read only the disposable app's accessibility tree. Native tests use the same
// named controls and actions that assistive technology uses.
let args = CommandLine.arguments
if args.count == 3 && args[1] == "--pid-at" {
  let path = URL(fileURLWithPath: args[2]).resolvingSymlinksInPath()
  if let running = NSWorkspace.shared.runningApplications.first(where: {
    $0.bundleURL?.resolvingSymlinksInPath().path == path.path && !$0.isTerminated
  }) { print(running.processIdentifier) }
  exit(0)
}
if args.count == 2 && args[1] == "--trusted" {
  print(AXIsProcessTrusted() ? "true" : "false")
  exit(0)
}
if args.count == 2 && args[1] == "--voiceover" {
  print(NSWorkspace.shared.isVoiceOverEnabled ? "true" : "false")
  exit(0)
}
guard args.count >= 4, let pid = Int32(args[1]) else { exit(2) }
let app = AXUIElementCreateApplication(pid)
func attribute(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
  var value: CFTypeRef?
  guard AXUIElementCopyAttributeValue(element, key as CFString, &value) == .success else {
    return nil
  }
  return value
}

func clickMenuItem(_ element: AXUIElement) -> Bool {
  guard let position = attribute(element, kAXPositionAttribute),
    let size = attribute(element, kAXSizeAttribute),
    CFGetTypeID(position) == AXValueGetTypeID(), CFGetTypeID(size) == AXValueGetTypeID()
  else { return false }
  var origin = CGPoint.zero
  var dimensions = CGSize.zero
  // The AX attributes were checked for the types required by AXValueGetValue.
  // swiftlint:disable force_cast
  guard AXValueGetValue(position as! AXValue, .cgPoint, &origin),
    AXValueGetValue(size as! AXValue, .cgSize, &dimensions),
    dimensions.width > 0, dimensions.height > 0
  else { return false }
  // swiftlint:enable force_cast
  let center = CGPoint(x: origin.x + dimensions.width / 2, y: origin.y + dimensions.height / 2)
  for type in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] {
    guard let event = CGEvent(
      mouseEventSource: nil, mouseType: type, mouseCursorPosition: center, mouseButton: .left)
    else { return false }
    event.post(tap: .cghidEventTap)
  }
  return true
}

let windows = attribute(app, kAXWindowsAttribute) as? [AXUIElement] ?? []
var queue = windows + (attribute(app, kAXChildrenAttribute) as? [AXUIElement] ?? [])
var seen = Set<AXUIElement>()
while let element = queue.popLast() {
  guard seen.insert(element).inserted else { continue }
  let role = attribute(element, kAXRoleAttribute) as? String
  if role == kAXMenuBarRole { continue }
  let values = [
    kAXIdentifierAttribute, kAXTitleAttribute, kAXDescriptionAttribute, kAXValueAttribute, kAXPlaceholderValueAttribute
  ]
  .compactMap { attribute(element, $0) as? String }
  if args[2] == "dump" {
    print(role ?? "", values)
  } else if values.contains(args[3]) {
    var succeeded = true
    switch args[2] {
    case "value":
      print(attribute(element, kAXValueAttribute) as? String ?? "")
      exit(0)
    case "press": succeeded = AXUIElementPerformAction(element, kAXPressAction as CFString) == .success
    case "click-menu-item": succeeded = role == kAXMenuItemRole && clickMenuItem(element)
    case "focus":
      succeeded =
        AXUIElementSetAttributeValue(element, kAXFocusedAttribute as CFString, kCFBooleanTrue)
        == .success
    case "focused": succeeded = attribute(element, kAXFocusedAttribute) as? Bool == true
    case "set":
      succeeded =
        AXUIElementSetAttributeValue(element, kAXValueAttribute as CFString, args[4] as CFString)
        == .success
    case "select":
      var target: AXUIElement? = element
      succeeded = false
      while let row = target {
        if attribute(row, kAXRoleAttribute) as? String == kAXRowRole {
          succeeded =
            AXUIElementSetAttributeValue(row, kAXSelectedAttribute as CFString, kCFBooleanTrue)
            == .success
          break
        }
        guard let parent = attribute(row, kAXParentAttribute),
          CFGetTypeID(parent) == AXUIElementGetTypeID()
        else { break }
        // The CFTypeID check above guarantees this CoreFoundation cast succeeds.
        // swiftlint:disable:next force_cast
        target = (parent as! AXUIElement)
      }
    case "range":
      var range = CFRange(location: Int(args[4])!, length: Int(args[5])!)
      succeeded =
        AXUIElementSetAttributeValue(
          element, kAXSelectedTextRangeAttribute as CFString, AXValueCreate(.cfRange, &range)!)
        == .success
    default: break
    }
    if succeeded {
      print("true")
      exit(0)
    }
  }
  queue += attribute(element, kAXChildrenAttribute) as? [AXUIElement] ?? []
  if let contents = attribute(element, kAXContentsAttribute) as? [AXUIElement] { queue += contents }
}
if args[2] != "dump" { print("false") }
