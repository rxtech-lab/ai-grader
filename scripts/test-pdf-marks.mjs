import assert from "node:assert/strict";
import fs from "node:fs/promises";
import library from "../internal/input/third_party/pdf-lib/pdf-lib.min.js";
import { annotatedPDF } from "../internal/input/pdf-marks.mjs";

const fixture = JSON.parse(await fs.readFile(new URL("../internal/input/testdata/review-rotations.json",import.meta.url)));
const {PDFDocument,PDFName,PDFDict,degrees} = library;
const pdf = await PDFDocument.create();
for (const {rotation} of fixture.pages) {
  const page = pdf.addPage([300,400]);
  page.setCropBox(...fixture.crop);
  page.setRotation(degrees(rotation));
  page.drawText("Reviewed page at "+rotation+" degrees",{x:42,y:110,size:12});
}
const marks = fixture.pages.map(({rotation},i) => ({
  mark: {page:i+1,bounds:fixture.bounds,note:"Review at "+rotation,deducted:2},title:"Reasoning",feedback:""
}));
const exported = await PDFDocument.load(await annotatedPDF(library,await pdf.save(),marks));
for (const [i,page] of exported.getPages().entries()) {
  const annotations = page.node.Annots();
  assert.equal(annotations.size(),1);
  const mark = annotations.lookup(0,PDFDict);
  assert.deepEqual(mark.get(PDFName.of("Rect")).asArray().map(n=>n.asNumber()),fixture.pages[i].rect);
  assert.equal(mark.get(PDFName.of("Contents")).decodeText(),"Reasoning\nReview at "+fixture.pages[i].rotation);
}
console.log("Four cropped and rotated PDF pages retained the expected rectangle and comment after export.");
