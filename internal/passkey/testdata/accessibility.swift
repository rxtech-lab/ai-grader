import ApplicationServices
import Foundation

// Read only the disposable app's accessibility tree. Native tests use the same
// named controls and actions that assistive technology uses.
let args = CommandLine.arguments
guard args.count == 4, let pid = Int32(args[1]) else { exit(2) }
let app = AXUIElementCreateApplication(pid)
func attribute(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, key as CFString, &value) == .success else { return nil }
    return value
}
let windows = attribute(app, kAXWindowsAttribute) as? [AXUIElement] ?? []
var queue = windows
var seen = Set<AXUIElement>()
while let element = queue.popLast() {
    guard seen.insert(element).inserted else { continue }
    let values = [kAXIdentifierAttribute, kAXTitleAttribute, kAXDescriptionAttribute, kAXValueAttribute]
        .compactMap { attribute(element, $0) as? String }
    if args[2] == "dump" { print(attribute(element, kAXRoleAttribute) as? String ?? "", values) }
    else if values.contains(args[3]) {
        let ok = args[2] != "press" || AXUIElementPerformAction(element, kAXPressAction as CFString) == .success
        if ok { print("true"); exit(0) }
    }
    queue += attribute(element, kAXChildrenAttribute) as? [AXUIElement] ?? []
    if let contents = attribute(element, kAXContentsAttribute) as? [AXUIElement] { queue += contents }
}
if args[2] != "dump" { print("false") }
