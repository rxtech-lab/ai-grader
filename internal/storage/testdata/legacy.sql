-- Schema created by the original TypeScript grader.
CREATE TABLE `contracts` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`graded_question_id` integer NOT NULL,
	`address` text NOT NULL,
	`abi` text NOT NULL,
	`deployed_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`graded_question_id`) REFERENCES `graded_questions`(`id`) ON UPDATE no action ON DELETE cascade
);

CREATE TABLE `graded_questions` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`student_id` text NOT NULL,
	`question_id` integer NOT NULL,
	`score` real DEFAULT 0 NOT NULL,
	`feedback` text DEFAULT '',
	`graded_at` integer,
	FOREIGN KEY (`student_id`) REFERENCES `students`(`student_id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`question_id`) REFERENCES `questions`(`id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX `graded_questions_student_question` ON `graded_questions` (`student_id`,`question_id`);
CREATE TABLE `homework_feedback` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`student_id` text NOT NULL,
	`feedback` text NOT NULL,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`student_id`) REFERENCES `students`(`student_id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX `homework_feedback_student_homework` ON `homework_feedback` (`student_id`,`homework_id`);
CREATE TABLE `homeworks` (
	`id` text PRIMARY KEY NOT NULL,
	`title` text NOT NULL,
	`description` text NOT NULL,
	`total_points` real NOT NULL,
	`spec` text NOT NULL,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL
);

CREATE TABLE `questions` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`index` integer NOT NULL,
	`title` text NOT NULL,
	`possible_score` real NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade
);

CREATE UNIQUE INDEX `questions_homework_index` ON `questions` (`homework_id`,`index`);
CREATE TABLE `students` (
	`student_id` text PRIMARY KEY NOT NULL,
	`name` text NOT NULL
);
CREATE TABLE `usage` (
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

CREATE UNIQUE INDEX `usage_student_homework` ON `usage` (`student_id`,`homework_id`);
