// Appended to the bundled CommonJS build of pdf-lib for local recovery.
const fs = require("node:fs");
const { PDFCatalog, PDFDocument } = module.exports;

async function recoverCatalog(source, dest) {
  const doc = await PDFDocument.load(fs.readFileSync(source), {
    throwOnInvalidObject: true,
    updateMetadata: false,
  });
  // When the trailer points to the wrong catalog generation, pdf-lib can
  // find the catalog among the parsed objects. Require an unambiguous tree.
  const catalogs = doc.context.enumerateIndirectObjects().filter(([, obj]) => obj instanceof PDFCatalog);
  if (catalogs.length !== 1) throw new Error("could not identify a unique PDF page catalog");
  const count = doc.getPageCount();
  if (count === 0 || count !== doc.catalog.Pages().Count().asNumber()) {
    throw new Error("could not recover the complete PDF page tree");
  }
  const bytes = await doc.save({ addDefaultPage: false, updateFieldAppearances: false });
  fs.writeFileSync(dest, bytes, { mode: 0o600, flag: "wx" });
}

recoverCatalog(...process.argv.slice(2)).catch((err) => {
  console.error(err.message);
  process.exitCode = 1;
});
