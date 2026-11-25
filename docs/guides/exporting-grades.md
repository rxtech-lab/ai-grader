---
slug: guides/exporting-grades
title: Exporting Grades
description: Export assignments, class grades, or customized reports to CSV and Excel
---

# Exporting Grades

Open the class from **Classes**, select a homework, and choose **Export
grades**. Choose which students to include and the file format, then preview the roster. Press
**Enter** to choose a destination and again to write the file. If the file
already exists, the app asks you to confirm replacement.

In the legacy workspace, open **Export → Choose homework**, highlight a record, and press **R** to edit
its gradebook name. **Enter** saves the name for review, usage, and exports.
The source rubric keeps its own title. Press **D** to open the delete dialog
for the highlighted homework. **Y** confirms and **Enter**, **N**, or **Esc**
cancels. A confirmed deletion hides the record and retains its grades,
feedback, and usage in the database. To grade the source file as a new
record, give the rubric a new homework ID.

For a legacy assignment, **C** on **Choose students** attaches a class.
Review unmatched students and choose their official names. The homework
remembers the class and its matches when you reopen it.

## Class exports and grade history

From **Classes**, open the course for the year and term you need, then press
**X**. Choose CSV or Excel, preview the rows, and select the destination.
The report lists each homework with the student's score, maximum, and grading
status. An ungraded row has a blank score, and a grade of zero shows as zero.

In an open class, press **V** to see all grades or **S** to open its students.
On **Classes**, press **S** to find a student and see their grades across
offerings.

## Export chat

On **Classes**, press **A**. Enter a request such as “List the
students in 2027 Fall MSBD5017” for a roster, or “Export the grades for 2027
Fall MSBD5016 and normalize HW2 to a maximum of 10” for a grade report.
Press **Enter** to send the request and add follow-up messages to refine it.
Use **PgUp/PgDn** to scroll the conversation, **Ctrl+E** to preview and
export, **Ctrl+S** to save the current recipe under a name, and **Ctrl+O** to
reopen a saved recipe.

Normalization preserves the original proportion. A score of `18/30`
appears as `6/10` in the normalized report. Saved recipes keep the selected
offerings and rules, so reopening them uses the grades currently in the
gradebook. Recorded scores and rubrics remain intact. Codex receives the
conversation and class and homework labels. The grader calculates report
rows and writes files locally.

## Formats and scope

- **Format** can be CSV (`.csv`) or Excel (`.xlsx`). Excel files contain a
  worksheet named **Grades**.
- **Graded students** includes students with a saved grade for every top-level
  question, including a grade of zero. **All students** also includes incomplete
  and ungraded records for the assignment. With a class attached, the preview
  and both export formats follow CSV roster order and use official names and
  IDs when supplied. **All students** also lists members with no submission.
  Students whose recorded names you chose to keep follow the roster.

For group homework, each credited member appears in **Graded students** even
when a teammate uploaded on their behalf. Each row uses that member's own
question scores. A member identified only by name has a blank student ID
unless an ID is available from the attached class.

## Single-homework row shape

| Column | Description |
| --- | --- |
| Student ID, Student Name | Student identity |
| Q1 Score, Q1 Max, … | Score and maximum for each top-level question in rubric order. A missing score is exported as zero. |
| Total Score | Sum of the question scores |
| Total Possible | Sum of the question maximums |
| Final Score | Total Score divided by Total Possible, scaled to the assignment's `totalPoints` and rounded to two decimal places. If Total Possible is zero, Final Score is zero. |
