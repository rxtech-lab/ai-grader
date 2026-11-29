import Foundation

package struct MarkEdit: Codable {
    package let operationId, gradebookId, studentId: String
    package let index, position: Int
    package let annotation, expected: Mark?
    package let adjustScore: Bool
    package init(key: EditKey, position: Int, expected: Mark?, mark: Mark?, adjust: Bool) {
        operationId = UUID().uuidString; gradebookId = key.book; studentId = key.row
        index = key.criterion; self.position = position; self.expected = expected; annotation = mark; adjustScore = adjust
    }
}
package struct PendingMark: Codable, Identifiable {
    package var id: String { edit.operationId }
    package let route: String
    package let edit: MarkEdit
    package init(route: String, edit: MarkEdit) { self.route = route; self.edit = edit }
}
// One atomically written file per operation. A crash cannot replace a newer draft.
package struct Journal {
    private let directory: URL
    package init(support: URL) { directory = support.appendingPathComponent("Pending Reviews") }
    package func persist(_ item: PendingMark) throws {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        try JSONEncoder().encode(item).write(to: directory.appendingPathComponent(item.id), options: .atomic)
    }
    package func pending(book: String) throws -> [PendingMark] {
        guard FileManager.default.fileExists(atPath: directory.path) else { return [] }
        return try FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
            .filter { UUID(uuidString: $0.lastPathComponent) != nil }.map { try JSONDecoder().decode(PendingMark.self, from: Data(contentsOf: $0)) }
            .filter { $0.edit.gradebookId == book }
    }
    package func finish(_ item: PendingMark) throws {
        do { try FileManager.default.removeItem(at: directory.appendingPathComponent(item.id)) }
        catch let error as CocoaError where error.code == .fileNoSuchFile {}
    }
}
