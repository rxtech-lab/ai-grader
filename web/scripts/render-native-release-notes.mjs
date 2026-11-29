import { readFile, writeFile } from "node:fs/promises";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ReleaseMarkdown } from "../src/components/ReleaseMarkdown.ts";

const [recordFile, destination] = process.argv.slice(2);
const { notes, notesVersion } = JSON.parse(await readFile(recordFile, "utf8"));
const body = renderToStaticMarkup(createElement(ReleaseMarkdown, {
  notes: notes || "No release notes were published for this build.",
  version: notesVersion,
  textOnlyImages: true,
}));

// AppKit reads this resource directly, including before the service starts.
await writeFile(destination, `<!doctype html><html><head><meta charset="utf-8"><style>
body { font: 12px -apple-system, sans-serif; text-align: left; }
</style></head><body>${body}</body></html>\n`);
