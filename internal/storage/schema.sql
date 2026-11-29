CREATE TABLE IF NOT EXISTS `contracts` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`graded_question_id` integer NOT NULL,
	`address` text NOT NULL,
	`abi` text NOT NULL,
	`deployed_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`graded_question_id`) REFERENCES `graded_questions`(`id`) ON UPDATE no action ON DELETE cascade
);

CREATE TABLE IF NOT EXISTS `graded_questions` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`student_id` text NOT NULL,
	`question_id` integer NOT NULL,
	`score` real DEFAULT 0 NOT NULL,
	`feedback` text DEFAULT '',
	`pdf_annotation` text,
	`graded_at` integer,
	FOREIGN KEY (`student_id`) REFERENCES `students`(`student_id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`question_id`) REFERENCES `questions`(`id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX IF NOT EXISTS `graded_questions_student_question` ON `graded_questions` (`student_id`,`question_id`);
CREATE TABLE IF NOT EXISTS `homework_feedback` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`student_id` text NOT NULL,
	`feedback` text NOT NULL,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`student_id`) REFERENCES `students`(`student_id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX IF NOT EXISTS `homework_feedback_student_homework` ON `homework_feedback` (`student_id`,`homework_id`);
CREATE TABLE IF NOT EXISTS `homeworks` (
	`id` text PRIMARY KEY NOT NULL,
	`title` text NOT NULL,
	`description` text NOT NULL,
	`total_points` real NOT NULL,
	`spec` text NOT NULL,
	`display_title` text,
	`is_deleted` integer NOT NULL DEFAULT 0,
	deleted_at INTEGER,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL
);

CREATE TABLE IF NOT EXISTS workspace_specs (
	workspace TEXT NOT NULL,
	homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
	PRIMARY KEY (workspace, homework_id)
);

CREATE TABLE IF NOT EXISTS `questions` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`index` integer NOT NULL,
	`title` text NOT NULL,
	`possible_score` real NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX IF NOT EXISTS `questions_homework_index` ON `questions` (`homework_id`,`index`);
CREATE TABLE IF NOT EXISTS `students` (
	`student_id` text PRIMARY KEY NOT NULL,
	`name` text NOT NULL
);

CREATE TABLE IF NOT EXISTS `usage` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`student_id` text NOT NULL,
	`input_tokens` integer DEFAULT 0 NOT NULL,
	`output_tokens` integer DEFAULT 0 NOT NULL,
	`cache_read_tokens` integer DEFAULT 0 NOT NULL,
	`cache_creation_tokens` integer DEFAULT 0 NOT NULL,
	`total_cost_usd` real DEFAULT 0 NOT NULL,
	`model` text DEFAULT '' NOT NULL,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`student_id`) REFERENCES `students`(`student_id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX IF NOT EXISTS `usage_student_homework` ON `usage` (`student_id`,`homework_id`);

CREATE TABLE IF NOT EXISTS classes (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL COLLATE NOCASE UNIQUE,
	deleted_at INTEGER
);

CREATE TABLE IF NOT EXISTS class_offerings (
	class_id INTEGER PRIMARY KEY REFERENCES classes(id) ON DELETE CASCADE,
	course_number TEXT NOT NULL COLLATE NOCASE CHECK (course_number <> ''),
	term TEXT NOT NULL CHECK (term IN ('Spring', 'Summer', 'Fall', 'Winter')),
	year INTEGER NOT NULL CHECK (year BETWEEN 1000 AND 9999),
	display_name TEXT NOT NULL,
	UNIQUE (course_number, term, year)
);

CREATE TABLE IF NOT EXISTS student_profiles (
	student_id TEXT PRIMARY KEY NOT NULL,
	name TEXT NOT NULL,
	first_name TEXT NOT NULL,
	last_name TEXT NOT NULL,
	email TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS deleted_students (
	student_id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	deleted_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS student_id_redirects (
	previous_id TEXT PRIMARY KEY NOT NULL,
	student_id TEXT NOT NULL REFERENCES student_profiles(student_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS student_current_id ON student_id_redirects(student_id);

CREATE TABLE IF NOT EXISTS class_members (
	class_id INTEGER NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	student_id TEXT NOT NULL,
	name TEXT NOT NULL,
	PRIMARY KEY (class_id, position)
);
CREATE UNIQUE INDEX IF NOT EXISTS class_member_student_id ON class_members(class_id, student_id) WHERE student_id <> '';

CREATE TABLE IF NOT EXISTS homework_classes (
	homework_id TEXT PRIMARY KEY REFERENCES homeworks(id) ON DELETE CASCADE,
	class_id INTEGER NOT NULL REFERENCES classes(id),
	UNIQUE (homework_id, class_id)
);

CREATE TABLE IF NOT EXISTS homework_roster_matches (
	homework_id TEXT NOT NULL,
	class_id INTEGER NOT NULL,
	student_id TEXT NOT NULL REFERENCES students(student_id),
	position INTEGER NOT NULL,
	PRIMARY KEY (homework_id, student_id),
	UNIQUE (homework_id, position),
	FOREIGN KEY (homework_id, class_id) REFERENCES homework_classes(homework_id, class_id) ON DELETE CASCADE,
	FOREIGN KEY (class_id, position) REFERENCES class_members(class_id, position)
);
CREATE INDEX IF NOT EXISTS class_student_matches ON homework_roster_matches(class_id, student_id);

CREATE TABLE IF NOT EXISTS group_submission_members (
	homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
	student_id TEXT NOT NULL REFERENCES students(student_id),
	submission_key TEXT NOT NULL,
	filename TEXT NOT NULL,
	evidence TEXT NOT NULL,
	PRIMARY KEY (homework_id, student_id)
);
CREATE INDEX IF NOT EXISTS group_submission_by_source ON group_submission_members(homework_id, submission_key);

CREATE TABLE IF NOT EXISTS saved_exports (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL COLLATE NOCASE UNIQUE,
	plan TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS deleted_annotations (
	id TEXT PRIMARY KEY,
	grade_id INTEGER NOT NULL,
	annotation TEXT NOT NULL,
	homework_id TEXT NOT NULL,
	student_id TEXT NOT NULL,
	deleted_at INTEGER NOT NULL
);
