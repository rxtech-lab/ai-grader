import AppKit
import ApplicationServices
import Foundation

// Read only the disposable app's accessibility tree. Native tests use the same
// named controls and actions that assistive technology uses.
let args = CommandLine.arguments
guard args.count >= 4, let pid = Int32(args[1]) else { exit(2) }
let app = AXUIElementCreateApplication(pid)
if args[2] == "key" {
  NSRunningApplication(processIdentifier: pid)?.activate(options: [])
  let key: CGKeyCode = args[3] == "next" ? 125 : 36
  for down in [true, false] {
    let event = CGEvent(keyboardEventSource: nil, virtualKey: key, keyDown: down)
    event?.flags = args[3] == "next" ? [.maskCommand, .maskAlternate] : []
    event?.postToPid(pid)
  }
  print("true")
  exit(0)
}
func attribute(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
  var value: CFTypeRef?
  guard AXUIElementCopyAttributeValue(element, key as CFString, &value) == .success else {
    return nil
  }
  return value
}
let windows = attribute(app, kAXWindowsAttribute) as? [AXUIElement] ?? []
var queue = windows
var seen = Set<AXUIElement>()
while let element = queue.popLast() {
  guard seen.insert(element).inserted else { continue }
  let values = [
    kAXIdentifierAttribute, kAXTitleAttribute, kAXDescriptionAttribute, kAXValueAttribute,
  ]
  .compactMap { attribute(element, $0) as? String }
  if args[2] == "dump" {
    print(attribute(element, kAXRoleAttribute) as? String ?? "", values)
  } else if values.contains(args[3]) {
    var ok = true
    switch args[2] {
    case "value":
      print(attribute(element, kAXValueAttribute) as? String ?? "")
      exit(0)
    case "select":
      var row: AXUIElement? = element
      ok = false
      while let current = row {
        if AXUIElementSetAttributeValue(current, kAXSelectedAttribute as CFString, kCFBooleanTrue)
          == .success
        {
          ok = true
          break
        }
        guard let parent = attribute(current, kAXParentAttribute) else { break }
        row = (parent as! AXUIElement)
      }
    case "press": ok = AXUIElementPerformAction(element, kAXPressAction as CFString) == .success
    case "focus":
      ok =
        AXUIElementSetAttributeValue(element, kAXFocusedAttribute as CFString, kCFBooleanTrue)
        == .success
    case "focused": ok = attribute(element, kAXFocusedAttribute) as? Bool == true
    case "set":
      ok =
        AXUIElementSetAttributeValue(element, kAXValueAttribute as CFString, args[4] as CFString)
        == .success
    case "range":
      var range = CFRange(location: Int(args[4])!, length: Int(args[5])!)
      ok =
        AXUIElementSetAttributeValue(
          element, kAXSelectedTextRangeAttribute as CFString, AXValueCreate(.cfRange, &range)!)
        == .success
    default: break
    }
    if ok {
      print("true")
      exit(0)
    }
  }
  queue += attribute(element, kAXChildrenAttribute) as? [AXUIElement] ?? []
  if let contents = attribute(element, kAXContentsAttribute) as? [AXUIElement] { queue += contents }
}
if args[2] != "dump" { print("false") }
