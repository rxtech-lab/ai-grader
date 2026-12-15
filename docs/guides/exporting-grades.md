---
slug: guides/exporting-grades
title: Exporting Grades
description: Export assignments, class grades, or customized reports to CSV and Excel
---

# Exporting Grades

Open the class from **Classes**, open a homework, and choose **Export**.
Choose whether to include ungraded students, then pick a destination with the
local file picker. The `.csv` or `.xlsx` extension selects the format. If the
file already exists, the app asks you to confirm replacement.

On a class's **Homework** tab, a homework card's menu offers **Rename**, which
changes its gradebook name for review, usage, and exports (the source rubric
keeps its own title), and **Delete**. A confirmed deletion hides the record and
retains its grades, feedback, and usage in the database. To grade the source
file as a new record, give the rubric a new homework ID.

## Class exports and grade history

From **Classes**, open the course for the year and term you need, then choose
**Export grades**. The **Grades** tab previews the rows.
The report lists each homework with the student's score, maximum, and grading
status. An ungraded row has a blank score, and a grade of zero shows as zero.

To correct a name or email for one class, open its **Students** tab and select
the pencil beside the student. You can also choose **Edit student** from the
student’s homework menu. The changes appear in that class’s roster and reports.

Use the main **Students** directory to change a shared student ID or see grades
across offerings. Class-specific fields keep their saved values when you update
the directory or import a roster.

To remove a student from just one class, right-click their roster or homework
row and choose **Remove Student from Class**. Confirm to hide that enrollment,
its submissions and its grades. To undo the removal, open **Recycle Bin** and
restore the enrollment for that class.

For group homework, right-click the group and choose **Rename Group**. The name
is saved for that hand-in, even if members are still pending. Renaming leaves
the original file, membership and grades intact.

## Export chat

Choose **Export** in the navigation rail. Enter a request such as “List the
students in 2027 Fall MSBD5017” for a roster, or “Export the grades for 2027
Fall MSBD5016 and normalize HW2 to a maximum of 10” for a grade report.
Choose an agent and model beside the send button. Press **Enter** to send the
request and add follow-up messages to refine it.
The draft's rows appear beside the chat. Choose **Export** and select Excel
or CSV to download the file in your browser. Choose **Save recipe** to save
the recipe under a name, and **Saved** to reopen one.

### Custom layouts and workbooks

Ask for the layout you need, and the agent arranges the export to match. For
example:

- “One row per student with a column for each homework, a total, and a
  percent” groups the rows by student, like a gradebook grid.
- “Only student ID, name, and HW2 score, and call the score column Mark”
  chooses, orders, and renames the columns.
- “The top 5 students in HW1 by percent” sorts the rows and keeps the
  first five.
- “Put each class on its own sheet” or “Add a roster sheet” writes several
  worksheets to one Excel workbook. Each sheet has its own classes, homework,
  filters, and layout.

The preview shows each sheet in its own tab. Excel downloads contain every
sheet. CSV holds one sheet, so a workbook's **Export** menu offers a CSV of
each sheet. In the macOS assistant, the table's **Export** menu offers the same
choices, and a PDF starts each sheet on a new page. Saved recipes keep the
layout and every sheet.

Normalization preserves the original proportion. A score of `18/30`
appears as `6/10` in the normalized report. Saved recipes keep the selected
offerings and rules, so reopening them uses the grades currently in the
gradebook. Recorded scores and rubrics remain intact. The selected agent receives the
conversation and class and homework labels. The grader calculates report
rows and writes files locally.

## Formats and scope

- **Format** can be CSV (`.csv`) or Excel (`.xlsx`). Excel files contain a
  worksheet named **Grades**, or one worksheet per sheet of a custom
  workbook. The header row is bold and stays visible while scrolling.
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
