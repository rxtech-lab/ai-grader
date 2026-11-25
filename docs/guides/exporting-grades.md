---
slug: guides/exporting-grades
title: Exporting Grades
description: CSV and Excel export of final grades
---

# Exporting Grades

Choose **Export** in the terminal menu and select an assignment. Choose which
students to include and the file format, then preview the roster. Press
**Enter** to choose a destination and again to write the file. If the file
already exists, the app asks you to confirm replacement.

## Formats and scope

- **Format** can be CSV (`.csv`) or Excel (`.xlsx`). Excel files contain a
  worksheet named **Grades**.
- **Graded students** includes students with a saved grade for every top-level
  question, including a grade of zero. **All students** also includes incomplete
  and ungraded records for the assignment.

## Row shape

| Column | Description |
| --- | --- |
| Student ID, Student Name | Student identity |
| Q1 Score, Q1 Max, … | Score and maximum for each top-level question in rubric order. A missing score is exported as zero. |
| Total Score | Sum of the question scores |
| Total Possible | Sum of the question maximums |
| Final Score | Total Score divided by Total Possible, scaled to the assignment's `totalPoints` and rounded to two decimal places. If Total Possible is zero, Final Score is zero. |
