"use strict";
let pdfView, pdfLibrary;

function markedQuestion(st, index) {
  const saved = gradesFor(st).find(g=>g.index===index);
  const pending = grading(st) && state.live.drawings?.[index];
  return pending ? {...saved, index, annotations:pending} : saved;
}

function marksOnFile(st, file) {
  return state.homework.questions.flatMap((_, i) => {
    const g=markedQuestion(st,i);
    return (g?.annotations || []).flatMap((mark, position) =>
      mark.file === file.key ? [{g, mark, position}] : []);
  });
}

function markLabel(g, mark) {
  const part = mark.part ? " · " + mark.part : "";
  return "Q" + (g.index + 1) + part;
}

function markPoints(g, mark) {
  if (g.score == null) return mark.deducted ?? null;
  const lost = state.homework.questions[g.index].totalPoints - g.score;
  const marks = g.annotations || [];
  if (marks.reduce((n, a) => n + (a.deducted || 0), 0) > lost + 1e-8) return null;
  return mark.deducted ?? (marks.length === 1 && !mark.part && !mark.bounds ? lost : null);
}

function markTitle(g, mark) {
  const points = markPoints(g, mark);
  return markLabel(g, mark) + (points == null ? "" : points > 0 ? " · −" + fmt(points) + (points === 1 ? " pt" : " pts") : " · Full credit");
}

function deductionNoteLabel(mark) {
  return "−" + fmt(mark.deducted) + (mark.part ? " · " + mark.part : "");
}

function deductionFeedback(g) {
  const feedback = g.feedback?.trim() || "";
  return /^full credit[.!]?$/i.test(feedback) ? "" : feedback;
}

function feedbackBeyondNotes(feedback, marks) {
  const shown = new Set(marks.flatMap(mark => {
    const note = mark.note.trim();
    return [note, deductionNoteLabel(mark) + "  " + note];
  }));
  if (shown.has(feedback)) return "";
  return feedback.split("\n").filter(line => !shown.has(line.trim())).join("\n").trim();
}

function markComment(g, mark) {
  const note = mark.note?.trim();
  if (!note) return g.feedback;
  if (g.score == null || !(mark.deducted > 0)) return note;
  const lost = state.homework.questions[g.index].totalPoints - g.score;
  if (Math.abs(mark.deducted - lost) >= 1e-8 || markPoints(g, mark) == null) return note;
  const feedback = feedbackBeyondNotes(deductionFeedback(g), [mark]);
  return feedback ? feedback + "\n\n" + note : note;
}

// Long part labels often repeat a heading ("Rule — 2, identifier"); show it once.
function sharedPartPrefix(parts) {
  if (parts.length < 2 || parts.some(p => !p)) return "";
  const first = parts[0], cut = first.indexOf(" — ");
  if (cut < 0) return "";
  const prefix = first.slice(0, cut + 3);
  return parts.every(p => p.startsWith(prefix) && p.length > prefix.length) ? prefix : "";
}

// Compact, single-line rows that jump to each marked answer in the PDF.
function annotationLinks(st, g, id, open) {
  const pdfs = filesFor(st).filter(f => f.kind === "pdf");
  const shown = (g.annotations || []).map((a, pos) => ({a, pos})).filter(({a}) => pdfs.some(f => f.key === a.file));
  if (!shown.length) return null;
  const prefix = sharedPartPrefix(shown.map(({a}) => a.part));
  const rows = shown.map(({a, pos}) => {
    const points = markPoints(g, a);
    const label = a.part ? a.part.slice(prefix.length) : a.bounds ? "Marked answer" : "Page comment";
    return el("button", {class: "mark-link state", title: markTitle(g, a) + " · " + a.file + " · Page " + a.page,
      onclick: () => goToAnnotation(g, pos, true)},
      el("span", {class: "mark-name body-medium"}, label),
      points > 0 ? el("span", {class: "mark-loss body-small"}, "−" + fmt(points)) : null,
      el("span", {class: "mark-page body-small"}, "p." + a.page));
  });
  const caption = (prefix ? prefix.slice(0, -3) : "Marked answers") + " · " + shown.length;
  return el("details", {id, class: "mark-group", open: open || shown.length <= 3},
    el("summary", {class: "label-large"}, caption), el("div", {class: "mark-links"}, ...rows));
}

function addAnnotationActions(actions, st, q, g) {
  const pdfs = filesFor(st).filter(f => f.kind === "pdf");
  if (!pdfs.length) return;
  const marks = g.annotations || [];
  if (marks.length === 1) actions.append(el("button", {class: "text-action state", onclick: () => editAnnotation(st, q, g, pdfs, 0)}, "Edit annotation"));
  if (marks.length > 1) actions.append(el("button", {class: "text-action state", onclick: () => {
    const dialog = byId("editor");
    const buttons = marks.map((a, pos) => el("button", {class: "action state", onclick: () => {
      dialog.close(); editAnnotation(st, q, g, pdfs, pos);
    }}, markTitle(g, a) + " · " + a.file + " · Page " + a.page));
    dialog.replaceChildren(el("h2", {class: "title-large", id: "editor-title"}, "Edit annotation"),
      el("div", {class: "mark-list"}, ...buttons), el("button", {class: "action state", onclick: () => dialog.close()}, "Close"));
    dialog.showModal();
  }}, "Edit annotations"));
  actions.append(el("button", {class: "text-action state", onclick: () => editAnnotation(st, q, g, pdfs, -1)}, marks.length ? "Add annotation" : "Annotate PDF"));
}

function positionBox(node, b) {
  Object.assign(node.style, {left: b.left * 100 + "%", top: b.top * 100 + "%", width: (b.right - b.left) * 100 + "%", height: (b.bottom - b.top) * 100 + "%"});
}

function editAnnotation(st, q, g, pdfs, position) {
  const original = g.annotations?.[position];
  const file = el("select", {}, ...pdfs.map(f => el("option", {value: f.key}, f.name)));
  file.value = pdfs.find(f => f.key === original?.file)?.key || pdfs.find(f => f.url === displayedFile)?.key || pdfs[0].key;
  const page = el("input", {type: "number", min: 1, step: 1, required: true, value: original?.page || 1});
  const part = el("input", {maxlength: 200, value: original?.part || "", placeholder: "e.g. (b)(ii)"});
  const note = el("textarea", {rows: 3, maxlength: 8000});
  note.value = original?.note || g.feedback || "";
  const img = el("img", {alt: "PDF page for selecting the answer"});
  const box = el("div", {class: "drawn-box", hidden: true});
  const surface = el("div", {class: "mark-surface"}, img, box);
  let bounds = original?.bounds || null, quote = original?.quote || "", anchor, request = 0;
  const paint = () => { box.hidden = !bounds; if (bounds) positionBox(box, bounds); };
  const point = e => {
    const r = surface.getBoundingClientRect();
    return {x: Math.max(0, Math.min(1, (e.clientX-r.left)/r.width)), y: Math.max(0, Math.min(1, (e.clientY-r.top)/r.height))};
  };
  surface.onpointerdown = e => {
    if (!img.complete || !img.naturalWidth || e.button !== 0) return;
    e.preventDefault(); anchor = point(e); surface.setPointerCapture(e.pointerId);
  };
  surface.onpointermove = e => {
    if (!anchor) return;
    const p = point(e);
    bounds = {left: Math.min(p.x,anchor.x), top: Math.min(p.y,anchor.y), right: Math.max(p.x,anchor.x), bottom: Math.max(p.y,anchor.y)};
    quote = ""; paint();
  };
  surface.onpointerup = e => {
    if (!anchor) return;
    surface.onpointermove(e); anchor = null;
    if (bounds.left === bounds.right || bounds.top === bounds.bottom) { bounds = null; paint(); }
  };
  surface.onpointercancel = () => { anchor = null; };
  const preview = () => {
    const f = pdfs.find(f => f.key === file.value);
    if (page.checkValidity()) img.src = f.url + "/pages/" + Number(page.value);
    else img.removeAttribute("src");
    paint();
  };
  const loadPages = async () => {
    const id = ++request;
    page.removeAttribute("max"); preview();
    const f = pdfs.find(f => f.key === file.value);
    try {
      const response = await fetch(f.url + "/pages");
      if (!response.ok) return;
      const data = await response.json();
      if (request === id) page.max = data.pages;
    } catch { /* Saving also validates the selected page. */ }
  };
  const clear = () => { bounds = null; quote = ""; paint(); };
  file.onchange = () => { clear(); page.value = 1; loadPages(); };
  page.oninput = () => { clear(); preview(); };
  loadPages();
  const fields = [el("label", {}, "PDF", file), el("label", {}, "Page", page), el("label", {}, "Subpart (optional)", part),
    el("div", {class: "body-small muted"}, "Drag over the answer to place or adjust its highlight."), surface,
    el("button", {type:"button",class:"action state",onclick:clear}, "Use page comment"), el("label", {}, "Comment", note)];
  const description = st.name + " · Q" + (g.index + 1) + " " + q.title;
  const target = {studentId: st.id, index: g.index, position, expected: original};
  if (original) fields.push(el("button", {type: "button", class: "action state", onclick: () => {
    byId("editor").close();
    openEditor("Remove PDF annotation?", description, [], () => postEdit("annotation", {...target, annotation: null}), "Remove");
  }}, "Remove annotation"));
  openEditor(original ? "Edit PDF annotation" : "Annotate PDF", description, fields, () => postEdit("annotation", {
    ...target, annotation: {file: file.value, page: Number(page.value), part: part.value.trim(), note: note.value.trim(), quote, bounds, deducted: original?.deducted},
  }));
}

const markPopover = document.getElementById("annotation-popover");
let popoverAnchor, hideTimer;

function closeMarkPopover() {
  clearTimeout(hideTimer);
  popoverAnchor?.removeAttribute("aria-describedby");
  popoverAnchor = null;
  markPopover.hidePopover?.();
  markPopover.hidden = true;
}

function placeMarkPopover() {
  if (!popoverAnchor) return;
  if (!popoverAnchor.isConnected) { closeMarkPopover(); return; }
  const r = popoverAnchor.getBoundingClientRect();
  if (r.bottom < 0 || r.top > innerHeight) { closeMarkPopover(); return; }
  const w = markPopover.offsetWidth, h = markPopover.offsetHeight;
  const below = r.bottom + 6;
  const top = below + h <= innerHeight-8 ? below : r.top - h - 6;
  markPopover.style.left = Math.max(8, Math.min(innerWidth-w-8, r.left+(r.width-w)/2)) + "px";
  markPopover.style.top = Math.max(8, Math.min(innerHeight-h-8, top)) + "px";
}

function showMarkPopover(anchor, notes) {
  clearTimeout(hideTimer);
  popoverAnchor?.removeAttribute("aria-describedby");
  popoverAnchor = anchor;
  anchor.setAttribute("aria-describedby", markPopover.id);
  markPopover.replaceChildren(...notes.map(({g,mark}) => {
    const points = markPoints(g,mark), note = markComment(g,mark);
    return el("div", {class:points > 0 ? "has-loss" : ""}, el("strong", {}, markTitle(g,mark)),
      points === 0 && /^full credit[.!]?$/i.test(note?.trim()) ? null : note);
  }));
  markPopover.hidden = false;
  markPopover.showPopover?.();
  placeMarkPopover();
}

function schedulePopoverClose() {
  clearTimeout(hideTimer);
  hideTimer = setTimeout(closeMarkPopover, 150);
}

function bindMarkPopover(button, notes) {
  button.onpointerenter = e => { if(e.pointerType !== "touch") showMarkPopover(button,notes); };
  button.onfocus = () => showMarkPopover(button,notes);
  button.onclick = () => showMarkPopover(button,notes);
  button.onpointerleave = button.onblur = schedulePopoverClose;
  return button;
}

markPopover.onpointerenter = () => clearTimeout(hideTimer);
markPopover.onpointerleave = schedulePopoverClose;
document.addEventListener("pointerdown", e => {
  if (popoverAnchor && !popoverAnchor.contains(e.target) && !markPopover.contains(e.target)) closeMarkPopover();
}, true);
document.addEventListener("keydown", e => { if (e.key === "Escape" && popoverAnchor) closeMarkPopover(); });
document.addEventListener("scroll", placeMarkPopover, true);
window.addEventListener("resize", placeMarkPopover);

function renderAnnotations() {
  if (!pdfView) return;
  const notes = marksOnFile(student(), pdfView.f);
  pdfView.download.hidden = notes.length === 0;
  const byPage = new Map();
  for (const n of notes) {
    if (!byPage.has(n.mark.page)) byPage.set(n.mark.page, []);
    byPage.get(n.mark.page).push(n);
  }
  for (const figure of pdfView.pages.children) {
    const number = Number(figure.dataset.page), group = byPage.get(number) || [];
    const paper = figure.querySelector(".paper");
    const signature = JSON.stringify(group.map(({g,mark,position}) => [g.index,position,mark,markPoints(g,mark),markComment(g,mark)]));
    if (paper.markSignature === signature || !paper.querySelector("img.page")) continue;
    paper.markSignature = signature;
    const previous = paper.querySelector(".answer-marks");
    if (popoverAnchor && previous?.contains(popoverAnchor)) closeMarkPopover();
    previous?.remove();
    if (!group.length) continue;
    const layer = el("div", {class:"answer-marks"});
    const pageNotes = [];
    for (const n of group) {
      if (!n.mark.bounds) { pageNotes.push(n); continue; }
      const label = markTitle(n.g, n.mark);
      const region = el("button", {class:"answer-highlight", id:"mark-"+n.g.index+"-"+n.position,
        "data-credit":String(markPoints(n.g,n.mark)===0), "aria-label":label}, el("span",{class:"mark-label"},markLabel(n.g,n.mark)));
      positionBox(region,n.mark.bounds);
      if (n.mark.bounds.top < .04) region.classList.add("label-below");
      layer.append(bindMarkPopover(region,[n]));
    }
    if (pageNotes.length) layer.append(bindMarkPopover(el("button", {class:"annotation-pin action state"},
      pageNotes.length === 1 ? markTitle(pageNotes[0].g,pageNotes[0].mark) : pageNotes.length + " comments"),pageNotes));
    paper.append(layer);
  }
}

function goToAnnotation(g, position, focus = false) {
  const a = g.annotations[position];
  const index = filesFor(student()).findIndex(f => f.kind === "pdf" && f.key === a.file);
  if (index < 0) return;
  if (index !== fileIndex) { fileIndex = index; renderFiles(); }
  if (pdfView) {
    pdfView.target = {page:a.page, id:a.bounds ? "mark-"+g.index+"-"+position : "", focus};
    scrollToAnnotation();
  }
}

function scrollToAnnotation() {
  if (!pdfView?.target) return;
  const {page, id, focus} = pdfView.target;
  const figure = Array.from(pdfView.pages.children).find(node => Number(node.dataset.page) === page);
  if (figure) {
    const target = id ? byId(id) : figure.querySelector(".annotation-pin");
    (target || figure).scrollIntoView({block:target ? "center" : "start"});
    if (focus) target?.focus({preventScroll:true});
    pdfView.target = null;
  }
}

function loadPDFLibrary() {
  if (!pdfLibrary) pdfLibrary = new Promise((resolve, reject) => {
    const script = el("script", {src: api("pdf-lib.min.js")});
    script.onload = () => resolve(window.PDFLib);
    script.onerror = () => { pdfLibrary = null; script.remove(); reject(new Error("Could not load the PDF writer.")); };
    document.head.append(script);
  });
  return pdfLibrary;
}

// Convert a box on the displayed, rotated crop box to native PDF coordinates.
function pdfRect(page, bounds, slot) {
  const {x, y, width, height} = page.getCropBox();
  const rotation = ((page.getRotation().angle % 360) + 360) % 360;
  const sideways = rotation === 90 || rotation === 270;
  const w = sideways ? height : width, h = sideways ? width : height;
  if (!bounds) {
    const size = Math.min(18, w / 3, h / 3), gap = size + 4;
    const perColumn = Math.max(1, Math.floor((h - 12) / gap));
    const left = Math.max(0, w - size - 8 - Math.floor(slot / perColumn) * gap);
    const top = Math.min(h - size, 8 + (slot % perColumn) * gap);
    bounds = {left:left/w, top:top/h, right:(left+size)/w, bottom:(top+size)/h};
  }
  const point = (u, v) => {
    switch (rotation) {
      case 90: return [x + v, y + u];
      case 180: return [x + width - u, y + v];
      case 270: return [x + width - v, y + height - u];
      default: return [x + u, y + height - v];
    }
  };
  const [ax, ay] = point(w*bounds.left,h*bounds.top), [bx, by] = point(w*bounds.right,h*bounds.bottom);
  return [Math.min(ax, bx), Math.min(ay, by), Math.max(ax, bx), Math.max(ay, by)];
}

async function downloadAnnotated(f) {
  const st = student();
  const notes = marksOnFile(st, f).map(({g, mark}) => ({page:mark.page, bounds:mark.bounds, credit:markPoints(g,mark)===0,
    title:markTitle(g,mark), comment:markComment(g,mark) || "No comment recorded."}));
  const button = pdfView.download;
  button.disabled = true;
  snackbar("Preparing annotated PDF…");
  try {
    const {PDFDocument, PDFHexString} = await loadPDFLibrary();
    const response = await fetch(f.url);
    if (!response.ok) throw new Error("Could not read the submitted PDF.");
    const pdf = await PDFDocument.load(await response.arrayBuffer(), {updateMetadata: false});
    const pages = pdf.getPages(), counts = new Map();
    for (const note of notes) {
      const page = pages[note.page - 1];
      if (!page) throw new Error("An annotation refers to a missing page. Edit its page number and try again.");
      const slot = counts.get(note.page) || 0;
      const rect = pdfRect(page, note.bounds, slot);
      const color = note.credit ? [.35,.80,.55] : [1,.77,.20];
      const attrs = {
        Type: "Annot", Rect: rect, P: page.ref,
        T: PDFHexString.fromText("Grader"), Subj: PDFHexString.fromText(note.title),
        Contents: PDFHexString.fromText(note.title + "\n" + note.comment), C: color, F: 4,
      };
      if (note.bounds) {
        const [x1,y1,x2,y2] = rect, w = x2-x1, h = y2-y1;
        attrs.Subtype = "Highlight";
        attrs.QuadPoints = [x1,y2,x2,y2,x1,y1,x2,y1];
        const appearance = pdf.context.flateStream("q /G gs " + color.join(" ") + " rg 0 0 " + w.toFixed(6) + " " + h.toFixed(6) + " re f Q", {
          Type:"XObject", Subtype:"Form", BBox:[0,0,w,h], Resources:{ExtGState:{G:{Type:"ExtGState",ca:.34,BM:"Multiply"}}},
        });
        attrs.AP = {N:pdf.context.register(appearance)};
      } else {
        attrs.Subtype = "Text"; attrs.Name = "Comment"; attrs.Open = false;
        counts.set(note.page, slot + 1);
      }
      page.node.addAnnot(pdf.context.register(pdf.context.obj(attrs)));
    }
    const url = URL.createObjectURL(new Blob([await pdf.save()], {type: "application/pdf"}));
    const name = f.key.split("/").pop().replace(/\.pdf$/i, "");
    const a = el("a", {href: url, download: (name + " - " + st.name + " - annotated.pdf").replace(/[\\/:*?"<>|]/g, "_")});
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
    snackbar("Annotated PDF ready");
  } catch (err) {
    snackbar(err.message || "Could not create the annotated PDF.", true);
  } finally {
    button.disabled = false;
  }
}
