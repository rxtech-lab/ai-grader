import AppKit
import GraderKit
import SwiftUI

enum SidebarItem: Hashable {
  case course(Int)
  case homework(String)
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
    List(selection: Binding(get: { model.review.selected }, set: { model.selectRow($0) })) {
      ForEach(model.review.visible) { row in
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
    }
    .contextMenu(forSelectionType: Row.ID.self) { ids in
      if let id = ids.first, let row = model.review.session?.rows.first(where: { $0.id == id }) {
        studentMenu(row)
      }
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
    .safeAreaInset(edge: .top, spacing: 0) {
      Picker("Queue filter", selection: $model.review.filter) {
        ForEach(QueueFilter.allCases, id: \.self) { Text($0.rawValue).tag($0) }
      }
      .labelsHidden()
      .pickerStyle(.segmented)
      .controlSize(.regular)
      .accessibilityLabel("Queue filter")
      .padding(.horizontal, 12).padding(.vertical, 8)
      .disabled(model.activeRoute.isEmpty)
    }
    .searchable(text: $model.review.search, placement: .sidebar, prompt: "Search students")
    .navigationSplitViewColumnWidth(min: 240, ideal: 280)
  }

  @ViewBuilder private func studentMenu(_ row: Row) -> some View {
    if row.queue >= 0 {
      let job = model.review.jobs[row.queue]
      if job?.active == true || job?.status == "queued" {
        Button(job?.status == "canceling" ? "Canceling Grading…" : "Cancel Grading", systemImage: "stop.circle") {
          cancelGrading(row)
        }
        .disabled(job?.status == "canceling")
      } else {
        let regrade = model.review.record(row)?.complete == true
        Button(regrade ? "Regrade…" : "Grade…", systemImage: regrade ? "arrow.clockwise" : "play") {
          if model.selectRow(row.id) { model.grade() }
        }
      }
      Divider()
    }
    Button("View Submissions…", systemImage: "doc.on.doc") { submissionsStudent = row }
      .disabled(row.kind == "roster" || row.kind == "group")
    Button("View Grades", systemImage: "checklist") {
      if model.selectRow(row.id) { showStudentGrades() }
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
      ToolbarItemGroup(placement: .primaryAction) {
        Button {
          model.grade()
        } label: {
          Label("Grade / Regrade", systemImage: "checkmark.seal")
        }
        .help("Grade or regrade the selected student")
        .disabled((model.review.current?.queue ?? -1) < 0)
        Menu {
          Section {
            ForEach([Editor.source, .rubric, .export], id: \.self) { item in
              Button(item.rawValue + "…", systemImage: item.symbol) { model.sheet = item }
            }
          }
          Section("Grading") {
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
              Button("Cancel Grading", systemImage: "stop.circle") {
                model.perform("Canceling grading…") {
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
    }
    ToolbarItem(placement: .primaryAction) {
      Menu {
        Section {
          ForEach([Editor.database, .directory, .bin], id: \.self) { item in
            Button(item.rawValue + "…", systemImage: item.symbol) { model.sheet = item }
          }
        }
        Section("Assistants") {
          ForEach([Editor.assistant, .exportChat], id: \.self) { item in
            Button(item.rawValue + "…", systemImage: item.symbol) {
              openWindow(id: "assistant", value: item)
            }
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
      ToolbarItem(placement: .primaryAction) {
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
