import AppKit
import GraderKit
import SwiftUI

enum SidebarItem: Hashable {
  case course(Int)
  case homework(String)
}

struct SubmissionRemoval {
  let student: Row
  let homework: Homework
  let generation: String
  let homeworkGeneration: Int
}

extension MainView {
  var sidebarSelection: Binding<SidebarItem?> {
    Binding(
      get: {
        if !model.activeRoute.isEmpty { return .homework(model.activeRoute) }
        return model.course.map { .course($0) }
      },
      set: { item in
        switch item {
        case .course(let id): chooseCourse(id)
        case .homework(let route):
          if route != model.activeRoute, let homework = model.homeworks.first(where: { $0.route == route }) {
            model.open(homework)
          }
        case nil: break
        }
      })
  }
  func chooseCourse(_ id: Int) {
    savedRoute = ""
    model.selectCourse(id)
    savedCourse = id
    savedBook = model.book
  }
  var currentCourse: Course? { model.courses.first { $0.id == model.course } }

  var sidebar: some View {
    List(selection: sidebarSelection) {
      Section("Classes") {
        ForEach(model.courses) { course in
          let current = course.id == model.course
          Label {
            Text(course.label).fontWeight(current ? .semibold : .regular)
          } icon: {
            Image(systemName: course.id == 0 ? "tray" : current ? "folder.fill" : "folder")
          }
          .tag(SidebarItem.course(course.id))
          .accessibilityElement(children: .combine)
          .accessibilityAddTraits(.isButton)
          .accessibilityAction { chooseCourse(course.id) }
          .accessibilityIdentifier("class-\(course.id)")
          .contextMenu {
            Button("Edit Class…", systemImage: "pencil") {
              model.selectCourse(course.id)
              model.sheet = .editClass
            }
            Button("Roster…", systemImage: "person.3") {
              model.selectCourse(course.id)
              model.sheet = .roster
            }
            Button("View Class Grades…", systemImage: "chart.bar.doc.horizontal") {
              model.selectCourse(course.id)
              model.sheet = .classReport
            }
            Divider()
            Button("Delete Class…", systemImage: "trash", role: .destructive) {
              removal = "/api/classes/\(course.id)"
            }
          }
        }
      }
      if model.course != nil {
        Section(currentCourse?.name ?? "Homework") {
          if model.homeworks.isEmpty {
            Text("No homework yet").foregroundStyle(.secondary).font(.callout)
              .selectionDisabled()
          }
          ForEach(model.homeworks) { homework in
            Label(homework.name, systemImage: "doc.text")
              .tag(SidebarItem.homework(homework.route))
              .accessibilityElement(children: .combine)
              .accessibilityAddTraits(.isButton)
              .accessibilityAction { model.open(homework) }
              .accessibilityIdentifier("homework-" + homework.id)
              .contextMenu {
                Button("Edit Rubric…", systemImage: "list.bullet.clipboard") {
                  model.open(homework)
                  model.sheet = .rubric
                }
                Button("Rename…", systemImage: "character.cursor.ibeam") {
                  model.open(homework)
                  model.sheet = .rename
                }
                Divider()
                Button("Delete Homework…", systemImage: "trash", role: .destructive) {
                  removal = homework.route
                }
              }
          }
        }
      }
    }
    .listStyle(.sidebar)
    .navigationSplitViewColumnWidth(min: 190, ideal: 230)
    .toolbar {
      ToolbarItem {
        Menu {
          ForEach([Editor.newClass, .roster, .newHomework, .importHomework], id: \.self) { item in
            Button(item.rawValue + "…", systemImage: item.symbol) { model.sheet = item }
              .disabled(item != .newClass && model.course == nil)
          }
        } label: {
          Label("Manage", systemImage: "plus")
        }
        .help("Add classes and homework")
      }
    }
  }

  var studentList: some View {
    let queue = model.review.visibleGroups
    return List(selection: Binding(get: { model.review.selected }, set: { model.selectRow($0) })) {
      if let queue {
        groupList(queue)
      } else {
        ForEach(model.review.visible) { row in studentRow(row) }
      }
    }
    .contextMenu(forSelectionType: Row.ID.self) { ids in
      if let id = ids.first, let row = model.review.session?.rows.first(where: { $0.id == id }) {
        studentMenu(row)
      }
    }
    .alert(
      "Remove Student from Homework?",
      isPresented: Binding(get: { submissionRemoval != nil }, set: { if !$0 { submissionRemoval = nil } }),
      presenting: submissionRemoval
    ) { target in
      Button("Move to Recycle Bin", role: .destructive) { removeSubmission(target) }
      Button("Cancel", role: .cancel) {}
    } message: { target in
      Text("""
        This hides \(target.student.name)’s submission and grades for “\(target.homework.name)”. \
        The class roster and files stay intact. You can restore it later.
        """)
    }
    .confirmEnrollmentRemoval($enrollmentRemoval) { target in
      model.perform("Removing student…") { try await target.remove(from: model) }
    }
    .sheet(item: $editingStudent) { edit in
      StudentSheet(model: model, original: edit.values, classID: edit.classID, onSave: {})
    }
    .sheet(item: $submissionsStudent) { student in
      StudentSubmissionsSheet(model: model, student: student) { homework in
        submissionsStudent = nil
        guard model.selectRow(student.id), homework.route != model.activeRoute else { return }
        if homework.classId != model.course { chooseCourse(homework.classId) }
        model.open(homework, row: student.id)
      }
    }
    .overlay {
      if model.activeRoute.isEmpty {
        ContentUnavailableView(
          "No Homework Open", systemImage: "doc.text.magnifyingglass",
          description: Text("Choose homework in the sidebar to review students."))
      } else if model.review.session == nil {
        ProgressView()
      } else if model.review.visible.isEmpty {
        ContentUnavailableView.search(text: model.review.search)
      }
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      if let progress = model.review.identificationProgress {
        IdentificationOverlay(progress: progress)
      }
    }
    // Search and filter belong to the student column's toolbar section, beside the list they filter.
    .toolbar {
      ToolbarItemGroup {
        queueFilterMenu
        ToolbarSearchField(
          text: $model.review.search,
          prompt: queue == nil ? "Search students" : "Search groups or students"
        )
        .frame(minWidth: 120, idealWidth: 170, maxWidth: 200)
        .disabled(model.activeRoute.isEmpty)
      }
    }
    .navigationSplitViewColumnWidth(min: 240, ideal: queue == nil ? 280 : 310)
  }

  private var queueFilterMenu: some View {
    let filter = model.review.filter
    return Menu {
      Section("Show") {
        ForEach(QueueFilter.allCases, id: \.self) { option in
          Button {
            model.review.filter = option
          } label: {
            if option == filter {
              Label(option.rawValue, systemImage: "checkmark")
            } else {
              Text(option.rawValue)
            }
          }
          .accessibilityAddTraits(option == filter ? .isSelected : [])
        }
      }
    } label: {
      Label(
        "Filter",
        systemImage: filter == .all
          ? "line.3.horizontal.decrease.circle" : "line.3.horizontal.decrease.circle.fill")
    }
    .disabled(model.activeRoute.isEmpty)
    .accessibilityLabel("Queue filter")
    .accessibilityValue(filter.rawValue)
    .help(filter == .all ? "Filter submissions" : "Showing \(filter.rawValue)")
  }

  func studentRow(_ row: Row) -> some View {
    HStack(spacing: 10) {
      Monogram(name: row.name, group: row.kind == "group")
      VStack(alignment: .leading, spacing: 1) {
        Text(row.name).lineLimit(1)
        Text(row.displayId).font(.caption).foregroundStyle(.secondary).lineLimit(1)
      }
      Spacer(minLength: 4)
      StatusBadge(status: RowStatus(review: model.review, row: row, displayTotal: model.displayTotal))
    }
    .padding(.vertical, 3)
    .tag(row.id)
    .accessibilityElement(children: .combine)
    .accessibilityIdentifier("student-" + row.id)
    .accessibilityLabel("\(row.name), \(row.displayId)")
  }

  @ViewBuilder func gradingMenu(_ row: Row, shared: Bool) -> some View {
    if row.queue >= 0 {
      let job = model.review.jobs[row.queue]
      if job?.active == true || job?.status == "queued" {
        let action = job?.identifyOnly == true ? "Identification" : "Grading"
        Button(job?.status == "canceling" ? "Canceling \(action)…" : "Cancel \(action)", systemImage: "stop.circle") {
          cancelGrading(row)
        }
        .disabled(job?.status == "canceling")
      } else {
        let regrade = model.review.isRegrade(row)
        let label = shared ? (regrade ? "Regrade Group…" : "Grade Group…")
          : (regrade ? "Regrade…" : "Grade…")
        Button(label, systemImage: regrade ? "arrow.clockwise" : "play") {
          if model.selectRow(row.id) { model.grade() }
        }
      }
    }
  }

  @ViewBuilder private func studentMenu(_ row: Row) -> some View {
    if row.queue >= 0 {
      gradingMenu(row, shared: model.review.session?.homework.groupWork == true)
      Divider()
    }
    if row.kind == "group", let team = model.review.group(containing: row.id) {
      renameGroupButton(team.group)
    }
    if let student = row.rosterStudent, let classID = model.review.session?.homework.classId {
      Button("Edit Student…", systemImage: "pencil") {
        editingStudent = StudentEdit(values: student, classID: classID)
      }
    }
    Button("View Submissions…", systemImage: "doc.on.doc") { submissionsStudent = row }
      .disabled(row.kind == "roster" || row.kind == "group")
    Button("View Grades", systemImage: "checklist") {
      if model.selectRow(row.id) { showStudentGrades() }
    }
    if row.kind == "student" || row.kind == "record", let snapshot = model.review.session {
      Divider()
      Button("Remove Student from Homework…", systemImage: "trash", role: .destructive) {
        submissionRemoval = SubmissionRemoval(
          student: row, homework: snapshot.homework, generation: model.generation,
          homeworkGeneration: snapshot.generation)
      }
      .disabled(model.review.cancellable(row))
    }
    if let student = row.rosterStudent, let id = student["studentId"],
      let classID = model.review.session?.homework.classId {
      Button("Remove Student from Class…", systemImage: "person.badge.minus", role: .destructive) {
        enrollmentRemoval = EnrollmentRemoval(
          classID: classID, studentID: id, name: row.name, generation: model.generation)
      }
      .disabled(model.review.cancellable(row))
    }
  }

  private func removeSubmission(_ target: SubmissionRemoval) {
    model.perform("Moving submission to Recycle Bin…") {
      let route = target.homework.route
      let student = target.student
      guard model.generation == target.generation, model.activeRoute == route,
        model.review.session?.generation == target.homeworkGeneration,
        model.review.session?.rows.contains(student) == true, !model.review.cancellable(student)
      else { throw GraderError("The submission changed. Reopen the student menu.") }
      guard !model.drafts.keys.contains(where: {
        $0.book == model.book && $0.route == route && $0.row == student.id
      }) else { throw GraderError("Finish editing this student’s grades before removing the submission.") }
      try await model.action(
        route + "/submissions/" + segment(student.id) + "/delete",
        values: ["homeworkGeneration": target.homeworkGeneration], delete: true)
    }
  }

  private func cancelGrading(_ row: Row) {
    let route = model.activeRoute + "/cancel"
    model.perform("Canceling submission…") {
      try await model.action(route, values: ["indices": [row.queue]])
    }
  }

  @ToolbarContentBuilder var workspaceToolbar: some ToolbarContent {
    if !model.activeRoute.isEmpty {
      ToolbarItem {
        Menu {
          Section {
            ForEach([Editor.source, .rubric, .export], id: \.self) { item in
              Button(item.rawValue + "…", systemImage: item.symbol) { model.sheet = item }
            }
          }
          Section("Grading") {
            let group = model.review.session?.homework.groupWork == true
            let regrade = model.review.current.map { model.review.isRegrade($0) } == true
            Button(
              group ? (regrade ? "Regrade Group…" : "Grade Group…")
                : (regrade ? "Regrade Selected Student…" : "Grade Selected Student…"),
              systemImage: regrade ? "arrow.clockwise" : "checkmark.seal"
            ) {
              model.grade()
            }
            .disabled((model.review.current?.queue ?? -1) < 0)
            if model.review.session?.homework.groupWork == true {
              let count = model.review.groupQuestions.count
              if count > 0 {
                Button("Grading Questions (\(count))", systemImage: "questionmark.bubble") {
                  groupQuestionStart = nil
                  showGroupQuestions = true
                }
              }
              let reports = model.review.unidentifiedReports
              Button("Identify Group Members (\(reports.count))", systemImage: "person.2") {
                model.identifyGroupMembers(reports)
              }
              .disabled(reports.isEmpty || !model.status.isEmpty)
            }
            Button("Grade Selected Submissions…", systemImage: "checklist") {
              model.sheet = model.review.session?.prepared == true ? .batchGrade : .source
            }
            Button("Grade All Pending", systemImage: "bolt") {
              guard model.review.session?.prepared == true else {
                model.sheet = .source
                return
              }
              model.perform("Queuing submissions…") {
                try await model.action(
                  model.activeRoute + "/grade", values: ["skipCompleted": true])
              }
            }
            if model.review.gradingActive {
              Button("Cancel All Jobs", systemImage: "stop.circle") {
                model.perform("Canceling jobs…") {
                  try await model.action(model.activeRoute + "/cancel")
                }
              }
            }
            if let row = model.review.current, model.review.cancellable(row) {
              Button("Cancel Selected Submission", systemImage: "xmark.circle") {
                cancelGrading(row)
              }
            }
          }
        } label: {
          Label("Homework", systemImage: "doc.text")
        }
        .accessibilityLabel("Homework")
        .help("Homework actions")
      }
      GlassToolbarSpacer()
    }
    ToolbarItem {
      Menu {
        Section {
          ForEach([Editor.database, .directory, .bin], id: \.self) { item in
            Button(item.rawValue + "…", systemImage: item.symbol) { model.sheet = item }
          }
        }
        Section {
          Button("Assistant…", systemImage: Editor.assistant.symbol) {
            openWindow(id: "assistant", value: Editor.assistant)
          }
        }
        Section("Containers") {
          Button(Editor.containers.rawValue + "…", systemImage: Editor.containers.symbol) {
            model.sheet = .containers
          }
          Button("Container Settings…", systemImage: "gearshape.2") {
            settingsCategory = SettingsCategory.container.rawValue
            openSettings()
          }
        }
        Section {
          Button(Editor.release.rawValue + "…", systemImage: Editor.release.symbol) {
            model.sheet = .release
          }
        }
      } label: {
        Label("Admin", systemImage: "ellipsis.circle")
      }
      .help("Gradebook administration")
    }
    if !model.activeRoute.isEmpty {
      GlassToolbarSpacer()
      ToolbarItem {
        Button {
          model.showGrades.toggle()
        } label: {
          Label("Grades", systemImage: "sidebar.right")
        }
        .help("Show or hide grades")
      }
    }
  }
}
