---
slug: guides/homework-spec
title: Homework Specification Format
description: How to write the homework spec that drives grading
---

# Homework Specification Format

A homework specification can be YAML (`.yaml` or `.yml`) or JSON (`.json`).
The grader validates required fields and point totals when it loads the file.

From **Classes**, open the course, term, and year for your homework. Press
**N** to create a rubric or **I** to import a YAML or JSON file into that
offering. Choose a saved homework and select **Edit homework** to change its
rubric. Choose **Questions** to add, edit, reorder, or remove a question. Each
question has its own description, points, answer key, options, and subquestions.

Press **Enter** to apply a single-line field, or **Ctrl+S** to apply
multiline text. Choose **Save homework spec** or press **Ctrl+S** in an
editor menu to save the whole draft. The editor shows the destination.
The class editor saves the rubric in the gradebook. An imported rubric can
then be edited in that offering. Answer-key edits apply to future grading and
leave saved grades and feedback intact. For other changes to a question with
recorded grades, the editor offers two ways to save the draft.

- **Save as new homework** saves the draft under a new ID. The original homework
  keeps its rubric and grades.
- **Replace existing homework** keeps the current ID. After confirmation, the
  grader clears grades for changed, moved, or removed questions and keeps grades
  for questions that stay in the same position with no edits beyond the answer
  key. Changing between individual and group grading during replacement clears
  all grades.

Press **Esc** in the save menu to return to the draft. In the legacy workspace,
editing a file-backed rubric updates the YAML or JSON source.

Choose **Grade submissions** from the homework's actions to grade using its
offering. Reusing an `id`, such as `HW2`, in another offering creates a separate
gradebook record. When importing a file, any course number, term, or year
declared by the rubric must match the open class.

For editor validation, reference the repository's
[`homework_schema.json`](https://github.com/sirily11/ai-grader/blob/main/homework_schema.json).
Add this directive to a YAML spec in the repository root and adjust the path
for a spec stored elsewhere.

```yaml
# yaml-language-server: $schema=./homework_schema.json
```

## Top-level fields

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | yes | Homework ID, unique within its class offering |
| `title` | string | yes | Display title |
| `description` | string | yes | Description shown to the grader |
| `totalPoints` | number | yes | Nonnegative point total the final grade is scaled to |
| `questions` | array | yes | Ordered list with at least one top-level question |
| `groupWork` | boolean | no | Set to `true` to grade one shared hand-in for all of its identified members. Defaults to `false`. |
| `courseNumber` | string | with `term` and `year` | Course number matching the imported class, such as `MSBD5017` |
| `term` | string | with `courseNumber` and `year` | Fall, Spring, Summer, or Winter |
| `year` | integer | with `courseNumber` and `term` | Four-digit academic year |

For group homework, use the description or individual questions to specify how
documented contributions affect credit. After class selection you can supply a
separate team list as a file or direct HTTPS download. For example, a CSV with
`Team,Student ID,Name,Contribution` columns can identify teammates for a
team-named ZIP. Membership and contribution evidence can also appear on PDF
pages or in files inside the archive.

## Question fields

Questions can contain nested `questions`.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `title` | string | yes | The question prompt |
| `description` | string | yes | Grading rubric / guidance for the model |
| `totalPoints` | number | yes | Nonnegative maximum points for this question |
| `answer` | string | no | The expected answer (used by the rubric) |
| `options` | string[] | no | Choices, for multiple-choice questions |
| `questions` | Question[] | no | Nested sub-questions |

The grader stores one score per top-level question. The model combines
sub-question scores into the parent's score, up to the parent's maximum.
See [Grading Pipeline](../architecture/grading-pipeline.md).

## Example

```yaml
# yaml-language-server: $schema=./homework_schema.json
id: "homework-1"
title: "Homework 1"
description: "This is the first homework for the course."
courseNumber: MSBD5017
term: Fall
year: 2027
totalPoints: 10
questions:
  - title: |
      Implement a proof-of-work algorithm that finds a nonce which,
      appended to "Hello, world!", yields a SHA-256 hash with at least
      four leading zeros.
    description: |
      The student should write code to justify their answer.
      The correct answer is 4250. Missing answer: deduct 2 points.
      Incorrect logic: deduct 6 points. Code doesn't run: deduct 2 points.
    totalPoints: 10
    answer: "4250"
  - title: Why do honest nodes still occasionally orphan blocks?
    description: The student writes the correct answer and proof.
    totalPoints: 20
    questions:
      - title: What determines whose block ends up on the consensus branch?
        description: Accept any explanation with similar logic. No answer = 0.
        totalPoints: 4
        answer: |
          Bitcoin selects the chain with the most cumulative
          proof-of-work; the fork resolves when the next block extends
          one tip, orphaning the other.
```

## Rubric tips

Use each question's `description` to explain what earns full or partial credit
and when to deduct points. The grader reviews code statically by default.
Enable `--run-code` and prepare the Docker image for the assignment's language
when the rubric requires observed behavior such as a Solidity `Transfer` event.
