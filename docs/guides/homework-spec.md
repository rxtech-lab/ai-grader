---
slug: guides/homework-spec
title: Homework Specification Format
description: How to write the homework spec that drives grading
---

# Homework Specification Format

A homework specification can be YAML (`.yaml` or `.yml`) or JSON (`.json`).
The grader validates required fields and point totals when it loads the file.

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
| `id` | string | yes | Unique homework id (becomes the `homeworks.id` primary key) |
| `title` | string | yes | Display title |
| `description` | string | yes | Description shown to the grader |
| `totalPoints` | number | yes | Nonnegative point total the final grade is scaled to |
| `questions` | array | yes | Ordered list with at least one top-level question |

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
