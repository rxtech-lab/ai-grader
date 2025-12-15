CREATE TABLE `contracts` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`graded_question_id` integer NOT NULL,
	`address` text NOT NULL,
	`abi` text NOT NULL,
	`deployed_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`graded_question_id`) REFERENCES `graded_questions`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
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
--> statement-breakpoint
CREATE UNIQUE INDEX `graded_questions_student_question` ON `graded_questions` (`student_id`,`question_id`);--> statement-breakpoint
CREATE TABLE `homework_feedback` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`student_id` text NOT NULL,
	`feedback` text NOT NULL,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`student_id`) REFERENCES `students`(`student_id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `homework_feedback_student_homework` ON `homework_feedback` (`student_id`,`homework_id`);--> statement-breakpoint
CREATE TABLE `homeworks` (
	`id` text PRIMARY KEY NOT NULL,
	`title` text NOT NULL,
	`description` text NOT NULL,
	`total_points` real NOT NULL,
	`spec` text NOT NULL,
	`created_at` integer DEFAULT (unixepoch()) NOT NULL
);
--> statement-breakpoint
CREATE TABLE `questions` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`homework_id` text NOT NULL,
	`index` integer NOT NULL,
	`title` text NOT NULL,
	`possible_score` real NOT NULL,
	FOREIGN KEY (`homework_id`) REFERENCES `homeworks`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `questions_homework_index` ON `questions` (`homework_id`,`index`);--> statement-breakpoint
CREATE TABLE `students` (
	`student_id` text PRIMARY KEY NOT NULL,
	`name` text NOT NULL
);
