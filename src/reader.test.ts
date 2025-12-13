import { test, expect, describe, it } from "vitest";
import { parseStudentInfo, readSubmissions } from "./reader";

test("parseStudentInfo", () => {
  const filePath = "zhaobailong_162887_HW2.pdf";
  const student = parseStudentInfo(filePath);
  expect(student.name).toBe("zhaobailong");
  expect(student.studentId).toBe("162887");
});
