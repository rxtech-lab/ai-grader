import { annotatedPDF } from "../../../internal/input/pdf-marks.mjs";
import type { Annotation, Grade, Homework, SubmissionFile } from "../api/types";
import { fmt } from "../components/common";

export interface Mark {
  question: number;
  position: number;
  mark: Annotation;
  pending: boolean; // Drawn during a live turn, before the score is recorded.
  grade?: Grade;
}

/** Every mark on a file, from saved grades and live drawings. */
export function marksOnFile(grades: Grade[], drawings: Record<number, Annotation[]> | null | undefined, file: SubmissionFile): Mark[] {
  const marks: Mark[] = [];
  const drawn = new Set<number>();
  for (const [q, list] of Object.entries(drawings ?? {})) {
    drawn.add(Number(q));
    list.forEach((mark, position) => mark.file === file.key && marks.push({ question: Number(q), position, mark, pending: true }));
  }
  for (const g of grades) {
    if (drawn.has(g.index)) continue;
    (g.annotations ?? []).forEach((mark, position) => mark.file === file.key && marks.push({ question: g.index, position, mark, pending: false, grade: g }));
  }
  return marks;
}

export const markLabel = (m: Mark) => `Q${m.question + 1}${m.mark.part ? " · " + m.mark.part : ""}`;

export function markTitle(m: Mark) {
  const d = m.mark.deducted;
  return markLabel(m) + (d != null && d > 0 ? ` · −${fmt(d)} ${d === 1 ? "pt" : "pts"}` : "");
}

const sanitize = (s: string) => s.replace(/[\\/:*?"<>|]/g, "_");

/** Writes a copy of the PDF with native highlights and comments for each mark. */
export async function downloadAnnotated(url: string, file: SubmissionFile, marks: Mark[], homework: Homework, studentName: string) {
  const { PDFDocument, PDFHexString } = await import("pdf-lib");
  const response = await fetch(url);
  if (!response.ok) throw new Error("Could not read the submitted PDF.");
  const saved = marks.filter(m => !m.pending).map(m => ({
    mark: m.mark, title: markTitle(m) + " · " + homework.questions[m.question]?.title, feedback: m.grade?.feedback,
  }));
  const bytes = await annotatedPDF({PDFDocument,PDFHexString}, await response.arrayBuffer(), saved);
  const blob = new Blob([bytes as BlobPart], {type:"application/pdf"});
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = sanitize(`${file.key.split("/").pop()!.replace(/\.pdf$/i, "")} - ${studentName} - annotated.pdf`);
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(href), 60000);
}
