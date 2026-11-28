"use strict";
const api = (p) => new URL(p, location.href).toString();
const byId = id => document.getElementById(id);
let state, selectedId, selectedSubmission, fileIndex = 0, following = true, connected = false;
let displayedStudent, displayedFile, gradeSignature, followedQuestion;
let displayTotal = null;
const student = () => state?.students.find(s => s.id === selectedId);
const filesFor = st => st ? state.files.filter(f => f.submission === st.submission) : [];
const liveFor = st => st && st.submission === state.live.submission;
const grading = st => liveFor(st) && ["grading", "canceling"].includes(state.live.phase);
const gradesFor = st => (grading(st) ? state.live.grades : st?.grades) || [];
const ICONS = {
  add: "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6v2z",
  remove: "M19 13H5v-2h14v2z",
  check: "M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z",
  error: "M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm1 15h-2v-2h2v2zm0-4h-2V7h2v6z",
  expand: "M16.59 8.59 12 13.17 7.41 8.59 6 10l6 6 6-6z",
  file: "M14 2H6c-1.1 0-1.99.9-1.99 2L4 20c0 1.1.89 2 1.99 2H18c1.1 0 2-.9 2-2V8l-6-6zm2 16H8v-2h8v2zm0-4H8v-2h8v2zm-3-5V3.5L18.5 9H13z",
  image: "M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z",
  code: "M9.4 16.6 4.8 12l4.6-4.6L8 6l-6 6 6 6 1.4-1.4zm5.2 0 4.6-4.6-4.6-4.6L16 6l6 6-6 6-1.4-1.4z",
  person: "M12 12c2.21 0 4-1.79 4-4s-1.79-4-4-4-4 1.79-4 4 1.79 4 4 4zm0 2c-2.67 0-8 1.34-8 4v2h16v-2c0-2.66-5.33-4-8-4z",
  download: "M19 9h-4V3H9v6H5l7 7 7-7zM5 18v2h14v-2H5z",
  open: "M19 19H5V5h7V3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14c1.1 0 2-.9 2-2v-7h-2v7zM14 3v2h3.59l-9.83 9.83 1.41 1.41L19 6.41V10h2V3h-7z",
  edit: "M3 17.25V21h3.75L17.81 9.94l-3.75-3.75L3 17.25zM20.71 7.04a1 1 0 0 0 0-1.41l-2.34-2.34a1 1 0 0 0-1.41 0l-1.83 1.83 3.75 3.75 1.83-1.83z",
};
const icon = (name) => {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24"); svg.setAttribute("class", "icon");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", ICONS[name]); svg.append(path);
  return svg;
};
const el = (tag, attrs = {}, ...children) => {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") node.className = v;
    else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
    else if (v !== false && v != null) node.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children) if (c != null && c !== false) node.append(c);
  return node;
};
const fmt = (n) => Number.isInteger(n) ? String(n) : String(Math.round(n * 100) / 100);
const tone = (score, total) => total <= 0 || score / total >= .85 ? "var(--md-good)" : score / total >= .6 ? "var(--md-warn)" : "var(--md-error)";

// Material linear progress: active indicator, gap, track, and stop indicator.
function progress(score, total) {
  const pct = total > 0 ? Math.max(0, Math.min(100, score / total * 100)) : 100;
  const color = tone(score, total);
  return el("div", { class: "progress", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": String(total), "aria-valuenow": String(score) },
    el("div", { class: "active", style: `width:${pct}%;background:${color}` }),
    pct < 100 ? el("div", { class: "track" }) : null,
    el("div", { class: "stop", style: `background:${color}` }));
}

function snackbar(text, error) {
  const bar = document.getElementById("snackbar");
  bar.querySelector("path").setAttribute("d", ICONS[error ? "error" : "check"]);
  document.getElementById("snack-text").textContent = text;
  bar.className = "body-medium show" + (error ? " error" : "");
  clearTimeout(snackbar.timer);
  snackbar.timer = setTimeout(() => bar.className = "body-medium", 2800);
}

function totals(grades) {
  const qs = state.homework.questions;
  const possible = qs.reduce((a, q) => a + q.totalPoints, 0);
  const raw = grades.reduce((a, g) => a + g.score, 0);
  if (grades.length < qs.length) {
    const gradedPoints = grades.reduce((sum, g) => sum + qs[g.index].totalPoints, 0);
    if (displayTotal !== null && possible > 0) {
      return { final: raw / possible * displayTotal, total: gradedPoints / possible * displayTotal };
    }
    return { final: raw, total: gradedPoints };
  }
  const total = displayTotal ?? state.homework.totalPoints;
  const fraction = possible > 0 ? raw / possible : 0;
  return { final: fraction * total, total, percentage: total > 0 ? fraction * 100 : null };
}

function renderFiles() {
  closeMarkPopover();
  const row = document.getElementById("files");
  const files = filesFor(student());
  row.hidden = files.length === 0;
  row.replaceChildren(...files.map((f, i) => el("button", {
    class: "chip state label-large", role: "tab", "aria-selected": String(i === fileIndex), title: f.name,
    onclick: () => { fileIndex = i; renderFiles(); },
  }, icon(f.kind === "pdf" || f.kind === "other" || f.kind === "document" ? "file" : f.kind === "image" ? "image" : "code"), el("span", {}, f.name))));
  const stage = document.getElementById("stage");
  const f = files[fileIndex];
  displayedFile = f?.url;
  pdfView = null;
  showPDF.token = (showPDF.token || 0) + 1;
  if (!f) {
    const message = state.live.phase === "saved" && !state.homework.groupWork
      ? "No submission file linked. Press F in View grades to choose the source."
      : "No submission files for this student.";
    stage.replaceChildren(el("div", { class: "frame" }, el("div", { class: "empty body-medium" }, icon("file"), message)));
    return;
  }
  if (f.kind === "pdf") {
    showPDF(stage, f);
  } else if (f.kind === "image") {
    stage.replaceChildren(el("div", { class: "frame" }, el("img", { src: f.url, alt: f.name })));
  } else if (f.kind === "text") {
    const pre = el("pre", {}, "Loading…");
    stage.replaceChildren(el("div", { class: "frame" }, pre));
    fetch(f.url).then(r => {
      if (!r.ok) throw new Error();
      return r.text();
    }).then(t => pre.textContent = t).catch(() => pre.textContent = "Could not load this file.");
  } else if (f.kind === "document") {
    const pre = el("pre", {}, "Extracting text…");
    stage.replaceChildren(el("div", { class: "frame" }, pre));
    fetch(f.url + "/text").then(r => {
      if (!r.ok) throw new Error();
      return r.text();
    }).then(t => pre.textContent = t || "This document has no text.").catch(() => {
      stage.replaceChildren(el("div", { class: "frame" }, el("div", { class: "empty body-medium" }, icon("file"), "Could not extract text from this document.",
        el("a", { class: "text-button state label-large", href: f.url, download: true, style: "margin:0" }, icon("download"), "Download"))));
    });
  } else {
    stage.replaceChildren(el("div", { class: "frame" }, el("div", { class: "empty body-medium" }, icon("file"), "This file can't be previewed.",
      el("a", { class: "text-button state label-large", href: f.url, download: true, style: "margin:0" }, icon("download"), "Download"))));
  }
}

// PDFs are rendered to page images by the server so every browser shows them
// the same way. The browser's own viewer is only a fallback.
let zoom = Number(localStorage.getItem("grader-zoom")) || 100;
function showPDF(stage, f) {
  const token = showPDF.token;
  const pages = el("div", { class: "pages" });
  const zoomLabel = el("span", { class: "label-large zoom-label" }, zoom + "%");
  const setZoom = (z) => {
    zoom = Math.max(50, Math.min(200, z));
    localStorage.setItem("grader-zoom", zoom);
    pages.style.setProperty("--page-width", `min(${zoom * 8.5}px, 100%)`);
    zoomLabel.textContent = zoom + "%";
  };
  const toolbar = el("div", { class: "doc-toolbar" },
    el("span", { class: "body-medium muted page-count" }, "Loading pages…"),
    el("button", { class: "icon-button state", title: "Zoom out (−)", onclick: () => setZoom(zoom - 10) }, icon("remove")),
    zoomLabel,
    el("button", { class: "icon-button state", title: "Zoom in (+)", onclick: () => setZoom(zoom + 10) }, icon("add")),
    el("a", { class: "text-button state label-large file-action", href: f.url, target: "_blank", rel: "noopener", style: "margin:0", "aria-label": "Open original", title: "Open original" }, icon("open"), el("span", {class: "tool-label"}, "Open original")));
  const download = el("button", {class: "action state file-action", hidden: true, title: "Download annotated PDF", "aria-label": "Download annotated PDF", onclick: () => downloadAnnotated(f)}, icon("download"), el("span", {class: "tool-label"}, "Download annotated PDF"));
  toolbar.append(download);
  pdfView = {f, pages, download, target: null};
  const frame = el("div", { class: "frame doc" }, toolbar, pages);
  stage.replaceChildren(frame);
  setZoom(zoom);
  fetch(f.url + "/pages").then(async r => {
    const data = await r.json();
    if (!r.ok) throw new Error(data.error || "render failed");
    return data.pages;
  }).then(count => {
    if (token !== showPDF.token) return;
    toolbar.querySelector(".page-count").textContent = count === 1 ? "1 page" : count + " pages";
    for (let i = 1; i <= count; i++) {
      const img = el("img", { class: "page", src: `${f.url}/pages/${i}`, alt: `Page ${i}`, loading: i <= 2 ? "eager" : "lazy" });
      img.addEventListener("load", () => img.classList.add("loaded"));
      img.addEventListener("error", () => {
        img.parentElement?.querySelector(".answer-marks")?.remove();
        placeMarkPopover();
        img.replaceWith(el("div", {class:"page failed body-medium"}, `Page ${i} could not be rendered.`));
      });
      pages.append(el("figure", { class: "page-wrap", "data-page": i }, el("div", {class: "paper"}, img),
        el("figcaption", { class: "body-small muted" }, `Page ${i} of ${count}`)));
    }
    renderAnnotations();
    scrollToAnnotation();
  }).catch(() => {
    if (token !== showPDF.token) return;
    stage.replaceChildren(el("iframe", { src: f.url + "#view=FitH", title: f.name }));
    snackbar("Showing the browser's PDF viewer because page rendering is unavailable.", true);
  });
}

function summaryScore(grades) {
  const {final, total, percentage} = totals(grades);
  return el("div", {class: "row"},
    el("strong", {class: "display-small", style: "color:" + (grades.length ? tone(final, total) : "inherit")}, grades.length ? fmt(final) : "—"),
    grades.length ? el("span", {class: "title-medium of"}, "/ " + fmt(total)) : null,
    percentage != null ? el("span", {class: "title-medium pct"}, fmt(percentage) + "%") : null);
}

const scaleDialog = byId("display-scale"), scaleInput = byId("display-points");

function openDisplayScale() {
  scaleInput.value = displayTotal ?? state.homework.totalPoints;
  scaleInput.setCustomValidity("");
  scaleDialog.showModal();
}

function setDisplayTotal(total) {
  scaleDialog.close();
  if (displayTotal === total) return;
  displayTotal = total;
  document.querySelector(".summary .row")?.replaceWith(summaryScore(gradesFor(student())));
  snackbar(total === null ? "Original total restored" : "Display total updated");
}

scaleDialog.querySelector("form").onsubmit = e => {
  e.preventDefault();
  const total = scaleInput.valueAsNumber;
  if (!Number.isFinite(total) || total <= 0) {
    scaleInput.setCustomValidity("Enter a total greater than zero.");
    scaleInput.reportValidity();
    return;
  }
  setDisplayTotal(total === state.homework.totalPoints ? null : total);
};
scaleInput.oninput = () => scaleInput.setCustomValidity("");
byId("reset-display-scale").onclick = () => setDisplayTotal(null);
byId("cancel-display-scale").onclick = () => scaleDialog.close();

function renderGrades(st, grades) {
  const body = byId("body");
  if (!st) {
    body.replaceChildren(el("p", {}, "No students in this batch."));
    return;
  }
  const live = grading(st);
  const questions = state.homework.questions;
  const parts = [el("div", {class: "summary"}, summaryScore(grades),
    el("div", {class: "summary-meta"},
      el("span", {class: "body-small muted"}, grades.length + " of " + questions.length + " questions graded" + (live && state.homework.groupWork ? " · Shared assessment" : "")),
      el("button", {type: "button", class: "text-action state", onclick: openDisplayScale}, "Display total")))];
  if (st.evidence) parts.push(el("div", {class: "body-small muted"}, "Membership · " + st.evidence));
  // Keep open rubrics in place while a later question is streaming.
  const expanded = new Set(Array.from(body.querySelectorAll("details[open]")).map(node => node.id));
  questions.forEach((q, i) => {
    const g = grades.find(g => g.index === i);
    const assessing = live && state.live.question === i && !g;
    const editScoreButton = g && !live ? el("button", {class: "icon-button sm state", title: "Edit score", "aria-label": "Edit score for Q" + (i + 1),
      onclick: () => editScore(st, q, g)}, icon("edit")) : null;
    const card = el("section", {class: "card", id: "question-" + i,"aria-current":assessing ? "step" : null},
      el("div", {class: "card-head"},
        el("span", {class: "avatar title-small"}, "Q" + (i + 1)),
        el("div", {class: "text"}, el("strong", {class: "title-medium"}, q.title),
          el("div", {class: "body-small muted"}, g ? fmt(g.score) + " of " + fmt(q.totalPoints) + " points" : assessing ? "Grading now" : "Awaiting grade")),
        editScoreButton));
    const marked = markedQuestion(st, i);
    if (g) {
      card.append(progress(g.score, q.totalPoints));
      const lost = q.totalPoints - g.score;
      if (lost > 0) {
        const feedback = deductionFeedback(g);
        const notes = (g.annotations || []).filter(a => a.deducted > 0 && a.note?.trim());
        const markedLoss = notes.reduce((sum, a) => sum + a.deducted, 0);
        const showNotes = notes.length && markedLoss <= lost + 1e-8 && (!feedback || Math.abs(markedLoss - lost) < 1e-8);
        const comment = showNotes ? feedbackBeyondNotes(feedback, notes) : feedback;
        const reasons = showNotes ? notes.map(a => el("div", {}, el("b", {}, deductionNoteLabel(a) + "  "), a.note.trim())) : [];
        card.append(el("div", {class:"loss-feedback body-medium feedback"},
          el("strong", {}, fmt(lost) + (fmt(lost) === "1" ? " point deducted" : " points deducted")),
          comment ? el("div", {}, comment) : null, ...reasons));
      } else if (g.feedback && !/^full credit[.!]?$/i.test(g.feedback.trim())) {
        const id = "feedback-" + i;
        card.append(el("details", {id, open:expanded.has(id)}, el("summary", {class:"label-large"}, "Comment"),
          el("div", {class:"body-medium feedback"}, g.feedback)));
      }
    }
    if (marked) {
      const id = "marks-" + i;
      const links = annotationLinks(st, marked, id, expanded.has(id));
      if (links) card.append(links);
    }
    if (q.description || q.answer) {
      const id = "rubric-" + i;
      card.append(el("details", {id, open: expanded.has(id)}, el("summary", {class: "label-large"}, "Rubric"),
        el("div", {class: "body-small feedback"}, [q.description, q.answer && "Answer key: " + q.answer].filter(Boolean).join("\n\n"))));
    }
    if (marked && !live) {
      const actions = el("div", {class: "card-actions"});
      addAnnotationActions(actions, st, q, marked);
      if (actions.childElementCount) card.append(actions);
    }
    parts.push(card);
  });
  if (st.feedback && !live && !/^full credit[.!]?$/i.test(st.feedback.trim())) {
    parts.push(el("div", {class:"title-small overline"}, "Overall feedback"), el("div", {class:"body-medium feedback"}, st.feedback));
  }
  body.replaceChildren(...parts);
}

// The dialog keeps the target student and question fixed throughout a save.
function openEditor(title, description, fields, submit, saveLabel = "Save") {
  const dialog = byId("editor");
  const error = el("div", {class: "status-error body-small", role: "alert", hidden: true});
  const save = el("button", {type: "submit", class: "action state primary"}, saveLabel);
  const cancel = el("button", {type: "button", class: "action state", onclick: () => dialog.close()}, "Cancel");
  const form = el("form", {}, el("h2", {id: "editor-title", class: "title-large"}, title),
    el("div", {class: "body-medium muted"}, description), ...fields, error, el("div", {class: "dialog-actions"}, cancel, save));
  form.onsubmit = async e => {
    e.preventDefault();
    save.disabled = true;
    save.textContent = "Saving…";
    try {
      await submit();
      if (dialog.firstChild === form) dialog.close();
      snackbar("Saved · " + description);
    } catch (err) {
      error.textContent = err.message;
      error.hidden = false;
    } finally {
      save.disabled = false;
      save.textContent = saveLabel;
    }
  };
  dialog.replaceChildren(form);
  dialog.showModal();
}

async function postEdit(endpoint, data) {
  const response = await fetch(api("api/" + endpoint), {
    method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(data),
  });
  if (!response.ok) throw new Error((await response.json()).error || "Could not save");
  // The session stream delivers committed edits to all tabs in server order.
}

function editScore(st, q, g) {
  const input = el("input", {type: "number", min: 0, max: q.totalPoints, step: "any", required: true, value: g.score, autofocus: true});
  const bump = delta => { input.value = fmt(Math.max(0, Math.min(q.totalPoints, Number(input.value) + delta))); };
  openEditor("Edit score", st.name + " · Q" + (g.index + 1) + " " + q.title, [
    el("label", {}, "Score out of " + fmt(q.totalPoints), input),
    el("div", {class: "card-actions"},
      el("button", {type: "button", class: "action state", onclick: () => bump(-.5)}, "−0.5"),
      el("button", {type: "button", class: "action state", onclick: () => bump(.5)}, "+0.5")),
  ], () => postEdit("score", {studentId: st.id, index: g.index, score: Number(input.value)}));
}

// Drag the side sheet by its header so it never hides the part being checked.
(() => {
  const sheet = document.getElementById("sheet"), handle = document.getElementById("drag");
  let start = null;
  handle.addEventListener("pointerdown", e => {
    if (e.target.closest("button") || matchMedia("(max-width: 720px)").matches) return;
    const r = sheet.getBoundingClientRect(), parent = sheet.parentElement.getBoundingClientRect();
    start = { x: e.clientX, y: e.clientY, left: r.left - parent.left, top: r.top - parent.top, parent };
    handle.setPointerCapture(e.pointerId);
  });
  handle.addEventListener("pointermove", e => {
    if (!start) return;
    const left = Math.max(0, Math.min(start.parent.width - sheet.offsetWidth, start.left + e.clientX - start.x));
    const top = Math.max(0, Math.min(start.parent.height - 64, start.top + e.clientY - start.y));
    Object.assign(sheet.style, { left: left + "px", top: top + "px", right: "auto" });
  });
  handle.addEventListener("pointerup", () => start = null);
})();

const sheet = document.getElementById("sheet"), fab = document.getElementById("fab"), toggleButton = document.getElementById("toggle");
const setSheet = (open) => {
  sheet.inert = !open;
  fab.inert = open;
  sheet.classList.toggle("hidden", !open);
  document.body.classList.toggle("sheet-open", open);
  fab.classList.toggle("hidden", open);
  toggleButton.setAttribute("aria-pressed", String(open));
};
const translucent = document.getElementById("translucent");
const setTranslucent = () => translucent.setAttribute("aria-pressed", String(sheet.classList.toggle("translucent")));
toggleButton.addEventListener("click", () => setSheet(sheet.classList.contains("hidden")));
document.getElementById("close").addEventListener("click", () => setSheet(false));
fab.addEventListener("click", () => setSheet(true));
translucent.addEventListener("click", setTranslucent);
const phaseLabels = {ready: "Ready", grading: "Grading", canceling: "Canceling", review: "Saved", saved: "Saved", finished: "Batch complete", canceled: "Canceled", error: "Grading stopped"};

function selectStudent(id, manual) {
  if (manual) following = false;
  selectedId = id;
  refresh();
}

function stepStudent(delta) {
  const index = state.students.findIndex(st => st.id === selectedId);
  const next = state.students[index + delta];
  if (next) selectStudent(next.id, true);
}

byId("students").addEventListener("change", e => selectStudent(e.target.value, true));
byId("previous").onclick = () => stepStudent(-1);
byId("next").onclick = () => stepStudent(1);
byId("follow").onclick = () => {
  following = !following;
  followedQuestion = null;
  refresh();
};

function refresh() {
  if (!state) return;
  const live = state.live;
  const active = state.students.find(s => s.submission === live.submission);
  let st = student();
  if (!st && !following && selectedSubmission >= 0) st = state.students.find(s => s.submission === selectedSubmission);
  if (!st || (following && active && !liveFor(st))) st = active || state.students[0];
  selectedId = st?.id;
  selectedSubmission = st?.submission;
  const switched = displayedStudent !== selectedId;
  if (switched) {
    fileIndex = 0;
    followedQuestion = null;
    byId("body").scrollTop = 0;
    byId("live-log").replaceChildren();
  }
  displayedStudent = selectedId;
  const pos = state.students.indexOf(st);
  byId("homework").textContent = state.title;
  byId("students").value = selectedId ?? "";
  byId("students").disabled = !st;
  byId("previous").disabled = pos <= 0;
  byId("next").disabled = pos < 0 || pos >= state.students.length - 1;
  byId("follow").disabled = !active;
  byId("follow").textContent = following ? "Following TUI" : "Follow TUI";
  byId("follow").setAttribute("aria-pressed", String(following));
  const label = phaseLabels[live.phase] || "Review";
  const statusStudent = live.phase === "saved" ? st : active;
  byId("session-status").textContent = connected ? [label, statusStudent?.name, live.detail].filter(Boolean).join(" · ") : "Reconnecting to the TUI…";
  if (switched || displayedFile !== filesFor(st)[fileIndex]?.url || !byId("stage").firstChild) renderFiles();
  renderActivity(st);
  const grades = gradesFor(st);
  const key = JSON.stringify([selectedId, grading(st), grades, grading(st) && live.question, grading(st) && live.drawings, st?.feedback, st?.evidence]);
  if (key !== gradeSignature) {
    gradeSignature = key;
    renderGrades(st, grades);
    renderAnnotations();
  }
  if (following && grading(st) && live.question != null) {
    const grade = markedQuestion(st, live.question);
    const position = (grade?.annotations?.length || 0) - 1;
    const location = JSON.stringify([live.question, position, grade?.annotations?.[position]]);
    if (followedQuestion === location) return;
    followedQuestion = location;
    const card = byId("question-" + live.question);
    if (card && !sheet.inert) card.scrollIntoView({block: "nearest"});
    if (position >= 0) goToAnnotation(grade, position);
  }
}

function renderActivity(st) {
  const lines = liveFor(st) ? state.live.log || [] : [];
  byId("activity").hidden = !lines.length && !grading(st);
  byId("live-title").textContent = grading(st) ? "Live grading" : "Grading activity";
  const log = byId("live-log");
  const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 6;
  lines.forEach((line, i) => {
    let node = log.children[i];
    if (!node) { node = el("div"); log.append(node); }
    node.className = line.kind === "summary" ? "summary-line" : line.kind;
    if (node.textContent !== line.text) node.textContent = line.text;
  });
  while (log.children.length > lines.length) log.lastChild.remove();
  if (following || atEnd) log.scrollTop = log.scrollHeight;
}

document.addEventListener("keydown", e => {
  if (e.defaultPrevented || e.altKey || e.metaKey || e.ctrlKey || byId("editor").open || scaleDialog.open ||
      e.target.closest("input, textarea, select, [contenteditable=true]")) return;
  if (e.key === "g" || e.key === "G") setSheet(sheet.classList.contains("hidden"));
  if (e.key === "t" || e.key === "T") setTranslucent();
  if (state && (e.key === "ArrowRight" || e.key === "ArrowLeft")) {
    e.preventDefault();
    stepStudent(e.key === "ArrowRight" ? 1 : -1);
  }
  if ((e.key === "+" || e.key === "=") && document.querySelector(".doc")) document.querySelector('.doc-toolbar [title^="Zoom in"]').click();
  if (e.key === "-" && document.querySelector(".doc")) document.querySelector('.doc-toolbar [title^="Zoom out"]').click();
});

setSheet(true);
const stream = new EventSource(api("api/events"));
stream.addEventListener("session", e => {
  state = JSON.parse(e.data);
  state.students ||= [];
  state.files ||= [];
  connected = true;
  document.title = "Grader · " + state.title;
  byId("students").replaceChildren(...state.students.map(s => el("option", {value: s.id}, s.name || s.id)));
  refresh();
});
stream.addEventListener("live", e => {
  if (!state) return;
  state.live = JSON.parse(e.data);
  refresh();
});
stream.onerror = () => {
  connected = false;
  byId("session-status").textContent = "Reconnecting to the TUI…";
};
