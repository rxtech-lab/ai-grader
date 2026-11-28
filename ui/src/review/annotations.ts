import type { Annotation, Bounds, Grade, Homework, SubmissionFile } from "../api/types";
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

// Convert a box on the displayed, rotated crop box to native PDF coordinates.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
function pdfRect(page: any, bounds: Bounds | undefined, slot: number) {
  const { x, y, width, height } = page.getCropBox();
  const rotation = ((page.getRotation().angle % 360) + 360) % 360;
  const sideways = rotation === 90 || rotation === 270;
  const w = sideways ? height : width, h = sideways ? width : height;
  if (!bounds) {
    const size = Math.min(18, w / 3, h / 3), gap = size + 4;
    const perColumn = Math.max(1, Math.floor((h - 12) / gap));
    const left = Math.max(0, w - size - 8 - Math.floor(slot / perColumn) * gap);
    const top = Math.min(h - size, 8 + (slot % perColumn) * gap);
    bounds = { left: left / w, top: top / h, right: (left + size) / w, bottom: (top + size) / h };
  }
  const point = (u: number, v: number) => {
    switch (rotation) {
      case 90: return [x + v, y + u];
      case 180: return [x + width - u, y + v];
      case 270: return [x + width - v, y + height - u];
      default: return [x + u, y + height - v];
    }
  };
  const [ax, ay] = point(w * bounds.left, h * bounds.top), [bx, by] = point(w * bounds.right, h * bounds.bottom);
  return [Math.min(ax, bx), Math.min(ay, by), Math.max(ax, bx), Math.max(ay, by)];
}

/** Writes a copy of the PDF with native highlights and comments for each mark. */
export async function downloadAnnotated(url: string, file: SubmissionFile, marks: Mark[], homework: Homework, studentName: string) {
  const { PDFDocument, PDFHexString } = await import("pdf-lib");
  const response = await fetch(url);
  if (!response.ok) throw new Error("Could not read the submitted PDF.");
  const pdf = await PDFDocument.load(await response.arrayBuffer(), { updateMetadata: false });
  const pages = pdf.getPages(), counts = new Map<number, number>();
  for (const m of marks.filter((x) => !x.pending)) {
    const page = pages[m.mark.page - 1];
    if (!page) throw new Error("An annotation refers to a missing page. Edit its page number and try again.");
    const slot = counts.get(m.mark.page) || 0;
    const rect = pdfRect(page, m.mark.bounds, slot);
    const credit = !(m.mark.deducted && m.mark.deducted > 0);
    const color = credit ? [0.35, 0.8, 0.55] : [1, 0.77, 0.2];
    const title = markTitle(m) + " · " + homework.questions[m.question]?.title;
    const comment = m.mark.note?.trim() || m.grade?.feedback || "No comment recorded.";
    const attrs: Record<string, unknown> = {
      Type: "Annot", Rect: rect, P: page.ref, T: PDFHexString.fromText("Grader"), Subj: PDFHexString.fromText(title),
      Contents: PDFHexString.fromText(title + "\n" + comment), C: color, F: 4,
    };
    if (m.mark.bounds) {
      const [x1, y1, x2, y2] = rect, w = x2 - x1, h = y2 - y1;
      attrs.Subtype = "Highlight";
      attrs.QuadPoints = [x1, y2, x2, y2, x1, y1, x2, y1];
      const appearance = pdf.context.flateStream(`q /G gs ${color.join(" ")} rg 0 0 ${w.toFixed(6)} ${h.toFixed(6)} re f Q`, {
        Type: "XObject", Subtype: "Form", BBox: [0, 0, w, h], Resources: { ExtGState: { G: { Type: "ExtGState", ca: 0.34, BM: "Multiply" } } },
      });
      attrs.AP = { N: pdf.context.register(appearance) };
    } else {
      attrs.Subtype = "Text";
      attrs.Name = "Comment";
      attrs.Open = false;
      counts.set(m.mark.page, slot + 1);
    }
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    page.node.addAnnot(pdf.context.register(pdf.context.obj(attrs as any)));
  }
  const blob = new Blob([(await pdf.save()) as BlobPart], { type: "application/pdf" });
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = sanitize(`${file.key.split("/").pop()!.replace(/\.pdf$/i, "")} - ${studentName} - annotated.pdf`);
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(href), 60000);
}
