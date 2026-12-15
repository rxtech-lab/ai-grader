import { useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from "react";
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, List, ListItemButton,
  ListItemText, Paper, Skeleton, Tab, Tabs, ToggleButton, Tooltip, Typography,
} from "@mui/material";
import { alpha } from "@mui/material/styles";
import DrawRounded from "@mui/icons-material/DrawRounded";
import DownloadRounded from "@mui/icons-material/DownloadRounded";
import OpenInNewRounded from "@mui/icons-material/OpenInNewRounded";
import ZoomInRounded from "@mui/icons-material/ZoomInRounded";
import ZoomOutRounded from "@mui/icons-material/ZoomOutRounded";
import CommentRounded from "@mui/icons-material/CommentRounded";
import FolderOffRounded from "@mui/icons-material/FolderOffRounded";
import HistoryRounded from "@mui/icons-material/HistoryRounded";
import { AnimatePresence, motion } from "motion/react";
import { errorText, hwPath, submissionFileURL } from "../api/client";
import type { Bounds, HomeworkSession, SubmissionFile } from "../api/types";
import { useFeedback } from "../components/Feedback";
import { downloadAnnotated, markTitle, marksOnFile, type Mark } from "./annotations";
import type { AnnotationTarget } from "./ReviewDialogs";
import { isMarkdown, previewWidth, TextPreview } from "./TextPreview";
import type { RowView } from "./useHomeworkSession";

export interface Focus {
  file: string;
  page: number;
  textStart?: number;
  nonce: number;
}

export function SubmissionViewer({ session, view, focus, zoom, setZoom, canEdit: editable, onEditMark, onNewMark, onChooseSource }: {
  session: HomeworkSession; view: RowView; focus: Focus | null; canEdit: boolean;
  zoom: number; setZoom: Dispatch<SetStateAction<number>>;
  onEditMark: (m: Mark) => void; onNewMark: (t: AnnotationTarget) => void; onChooseSource: () => void;
}) {
  const feedback = useFeedback();
  const latest = view.row.submission;
  const attempts = view.row.reviewAttempts ?? session.submissions.find((sub) => sub.index === latest)?.attempts;
  const [attemptIndex, setAttemptIndex] = useState(latest);
  const [pickerOpen, setPickerOpen] = useState(false);
  const historical = attemptIndex !== latest;
  const canEdit = editable && !historical;
  const attempt = attempts?.find((item) => item.index === attemptIndex);
  const late = attempt?.late ?? view.row.late;
  const canChooseAttempt = attempts && attempts.length > 1;
  const relatedFiles = useMemo(() => {
    const indices = new Set(attempts?.map((item) => item.index) ?? [latest]);
    return session.files.filter((file) => indices.has(file.submission));
  }, [session.files, attempts, latest]);
  const keyCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const file of relatedFiles) counts.set(file.key, (counts.get(file.key) ?? 0) + 1);
    return counts;
  }, [relatedFiles]);
  const files = useMemo(() => relatedFiles.filter((file) => file.submission === attemptIndex), [relatedFiles, attemptIndex]);
  const drawings = !historical && view.grading ? view.job?.drawings : null;
  const fileMarks = useMemo(() => files.map((file) => historical && keyCounts.get(file.key) !== 1
    ? [] : marksOnFile(view.grades, drawings, file)), [files, view.grades, drawings, historical, keyCounts]);
  const [active, setActive] = useState<number | null>(null);
  const [draw, setDraw] = useState(false);
  const [preview, setPreview] = useState<{ file: string; layout: boolean } | null>(null);
  const base = `${hwPath(session.homework.classId, session.homework.id)}/files`;
  const focusedFile = focus && (relatedFiles.find((file) => file.submission === latest && file.key === focus.file) ??
    relatedFiles.find((file) => file.key === focus.file && keyCounts.get(file.key) === 1));
  const focusAttempt = focusedFile?.submission;
  const focusIndex = focusedFile ? relatedFiles.filter((file) => file.submission === focusAttempt).indexOf(focusedFile) : -1;
  useEffect(() => {
    if (focus && focusAttempt != null) {
      setAttemptIndex(focusAttempt);
      setActive(focusIndex);
      setDraw(false);
      setPreview({ file: focus.file, layout: focus.textStart == null });
    }
  }, [focus, focusAttempt, focusIndex]);

  const attemptLabel = attempt?.label ?? (attemptIndex === latest ? "Latest submission" : attempt?.number ? `Attempt ${attempt.number}` : "Earlier submission");
  const attemptControls = (canChooseAttempt || late) ? (
    <Box sx={{ display: "flex", alignItems: "center", gap: 1, px: 1.5, py: 0.5, borderBottom: 1, borderColor: "divider" }}>
      {canChooseAttempt && (
        <>
          <Button size="small" aria-label="Choose submission attempt" aria-haspopup="dialog" startIcon={<HistoryRounded />} onClick={() => setPickerOpen(true)}>
            {attemptLabel}
          </Button>
          <Dialog open={pickerOpen} onClose={() => setPickerOpen(false)} maxWidth="xs" fullWidth aria-labelledby="attempt-picker-title">
            <DialogTitle id="attempt-picker-title">Choose submission attempt</DialogTitle>
            <DialogContent sx={{ px: 1.5 }}>
              <List disablePadding>
                {attempts.map((item) => (
                  <ListItemButton key={item.index} selected={item.index === attemptIndex} aria-current={item.index === attemptIndex} onClick={() => {
                    if (item.index !== attemptIndex) {
                      setAttemptIndex(item.index);
                      setActive(null);
                      setDraw(false);
                      setPreview(null);
                    }
                    setPickerOpen(false);
                  }} sx={{ gap: 1.5 }}>
                    <ListItemText primary={item.label ?? (item.number ? `Attempt ${item.number}` : "Unnumbered submission")}
                      secondary={item.modifiedAt > 0 ? `Files modified ${new Date(item.modifiedAt).toLocaleString()}` : undefined} />
                    {item.index === latest && !item.label && <Chip size="small" label="Latest" />}
                    {item.late && <Chip size="small" color="warning" label="Late" variant="outlined" />}
                  </ListItemButton>
                ))}
              </List>
            </DialogContent>
            <DialogActions><Button onClick={() => setPickerOpen(false)}>Close</Button></DialogActions>
          </Dialog>
        </>
      )}
      {late && <Chip size="small" color="warning" label="Late" variant="outlined" />}
    </Box>
  ) : null;

  if (files.length === 0) {
    return (
      <Box sx={{ height: "100%", display: "flex", flexDirection: "column" }}>
        {attemptControls}
        <Box sx={{ flex: 1, display: "grid", placeContent: "center", justifyItems: "center", p: 4, textAlign: "center", color: "text.secondary" }}>
          <FolderOffRounded sx={{ fontSize: 56, opacity: 0.5 }} />
          <Typography variant="h6" color="text.primary" sx={{ mt: 1 }}>{view.row.kind === "roster" ? "No submission from this student" : "Submission files unavailable"}</Typography>
          <Typography sx={{ mt: 1, maxWidth: 380 }}>
            {view.row.kind === "roster" ? "This roster student has no hand-in in the selected submissions." : "Choose the submissions folder to view and annotate this student's files."}
          </Typography>
          {view.row.kind !== "roster" && <Button variant="outlined" sx={{ mt: 2 }} onClick={onChooseSource}>Choose submissions…</Button>}
        </Box>
      </Box>
    );
  }
  const initialIndex = Math.max(0, fileMarks.findIndex((marks) => marks.some((m) => !m.pending)));
  const fileIndex = active === null ? initialIndex : Math.min(active, files.length - 1);
  const file = files[fileIndex];
  const path = `${base}/${file.id}`;
  const url = submissionFileURL(path, session.generation);
  const isPDF = file.kind === "pdf";
  const isDocument = file.kind === "document";
  const isText = file.kind === "text";
  const markdown = isText && isMarkdown(file.key);
  const canAnnotate = isPDF || isDocument || isText;
  const marks = fileMarks[fileIndex];
  const defaultLayout = markdown && marks.length === 0 ||
    isDocument && marks.length > 0 && marks.every((m) => m.mark.textStart == null);
  const layout = preview?.file === file.key ? preview.layout : defaultLayout;
  const hasPages = isPDF || (isDocument && layout);
  const textMode = (isDocument || isText) && !hasPages && (!markdown || !layout);
  const initialMark = active === null && preview === null
    ? marks.find(({ mark, pending }) => !pending && (hasPages ? mark.textStart == null : textMode && mark.textStart != null))?.mark
    : undefined;
  const fileFocus = focusedFile === file ? focus : initialMark ? {
    file: file.key, page: initialMark.page, textStart: initialMark.textStart, nonce: 0,
  } : null;
  const download = () => feedback.run("Preparing annotated PDF…", () => downloadAnnotated(url, file, marks, session.homework, view.row.name), "Annotated PDF ready");

  return (
    <Box sx={{ height: "100%", display: "flex", flexDirection: "column", minHeight: 0 }}>
      {attemptControls}
      <Box sx={{ display: "flex", alignItems: "center", borderBottom: 1, borderColor: "divider", px: 1, gap: 0.5, minHeight: 52 }}>
        <Tabs value={fileIndex} onChange={(_, v) => { setActive(v); setDraw(false); }} variant="scrollable" aria-label="Submission files" sx={{ flex: 1, minWidth: 0, minHeight: 44 }}>
          {files.map((f) => (
            <Tab key={f.id} label={<Box component="span" sx={{ maxWidth: "100%", overflowWrap: "anywhere" }}>{f.name}</Box>}
              sx={{ minHeight: 44, minWidth: "min(90px, 100%)", maxWidth: "min(320px, 100%)", alignItems: "flex-start", textAlign: "start" }} />
          ))}
        </Tabs>
        {canAnnotate && (
          <>
            <Tooltip title="Zoom out"><IconButton aria-label="Zoom out" size="small" onClick={() => setZoom((z) => Math.max(0.5, z - 0.15))}><ZoomOutRounded fontSize="small" /></IconButton></Tooltip>
            <Typography variant="caption" sx={{ width: 40, textAlign: "center" }}>{Math.round(zoom * 100)}%</Typography>
            <Tooltip title="Zoom in"><IconButton aria-label="Zoom in" size="small" onClick={() => setZoom((z) => Math.min(2.5, z + 0.15))}><ZoomInRounded fontSize="small" /></IconButton></Tooltip>
          </>
        )}
        {(isDocument || markdown) && (
          <Button size="small" onClick={() => { setPreview({ file: file.key, layout: !layout }); setDraw(false); }}>
            {layout ? (markdown ? "Source" : "Text") : (markdown ? "Preview" : "Layout")}
          </Button>
        )}
        {canAnnotate && !historical && (
          <Tooltip title={canEdit ? (hasPages ? "Drag on a page to add a mark" : "Select text to add a mark") : "Marks can be added after the question is graded"}>
            <span>
              <ToggleButton value="draw" size="small" selected={draw} disabled={!canEdit} onChange={() => {
                if (markdown && layout) setPreview({ file: file.key, layout: false });
                setDraw(!draw);
              }} sx={{ borderRadius: 99, px: 1.5, ml: 0.5, gap: 0.5 }}>
                <DrawRounded fontSize="small" /> Mark
              </ToggleButton>
            </span>
          </Tooltip>
        )}
        {isPDF && (
          <Tooltip title="Download annotated PDF">
            <span><IconButton size="small" disabled={!marks.some((m) => !m.pending)} onClick={download}><DownloadRounded fontSize="small" /></IconButton></span>
          </Tooltip>
        )}
        <Tooltip title="Open original"><IconButton size="small" component="a" href={url} target="_blank"><OpenInNewRounded fontSize="small" /></IconButton></Tooltip>
      </Box>
      {draw && canEdit && textMode && (
        <Typography variant="body2" sx={{ px: 2, py: 0.75, bgcolor: "action.hover" }}>Select text to add a mark.</Typography>
      )}
      <Box sx={{ flex: 1, minHeight: 0, overflow: "auto", bgcolor: (t) => (t.palette.mode === "dark" ? "#0D0F13" : "#E9EBF2") }}>
        {hasPages && (
          <PdfPages key={url} url={path} generation={session.generation} file={file} marks={marks.filter((m) => m.mark.textStart == null)} zoom={zoom} draw={draw && canEdit}
            focusPage={fileFocus?.textStart == null ? fileFocus : null} onMark={(m) => !m.pending && canEdit && onEditMark(m)}
            onDraw={(page, bounds) => { setDraw(false); onNewMark({ question: null, position: -1, original: null, file: file.key, page, bounds }); }} />
        )}
        {file.kind === "image" && <Box sx={{ p: 3, textAlign: "center" }}><img src={url} alt={file.name} style={{ maxWidth: "100%", borderRadius: 8, boxShadow: "0 4px 24px rgba(0,0,0,.15)" }} /></Box>}
        {(isDocument || isText) && !hasPages && (
          <TextPreview key={url} base={base} generation={session.generation} file={file} files={files} zoom={zoom} markdown={!textMode} marks={marks}
            selecting={draw && canEdit} focus={fileFocus} onMark={canEdit ? onEditMark : undefined}
            onSelect={(textStart, quote) => {
              setDraw(false);
              onNewMark({ question: null, position: -1, original: null, file: file.key, page: 1, textStart, quote });
            }} />
        )}
        {file.kind === "other" && (
          <Box sx={{ p: 6, textAlign: "center" }}>
            <Typography color="text.secondary">This file type cannot be previewed.</Typography>
            <Button sx={{ mt: 2 }} variant="outlined" href={url} target="_blank">Download</Button>
          </Box>
        )}
      </Box>
    </Box>
  );
}

function PdfPages({ url, generation, file, marks, zoom, draw, focusPage, onMark, onDraw }: {
  url: string; generation: number; file: SubmissionFile; marks: Mark[]; zoom: number; draw: boolean; focusPage: Focus | null;
  onMark: (m: Mark) => void; onDraw: (page: number, b: Bounds) => void;
}) {
  const [pages, setPages] = useState<number | null>(null);
  const [error, setError] = useState("");
  const refs = useRef<Record<number, HTMLDivElement | null>>({});
  const focusedPage = focusPage?.page;
  const focusNonce = focusPage?.nonce;
  useEffect(() => {
    const controller = new AbortController();
    fetch(submissionFileURL(`${url}/pages`, generation), { signal: controller.signal }).then(async (r) => {
      const data = await r.json();
      if (!r.ok) throw new Error(data.error || `Preview unavailable (HTTP ${r.status})`);
      setPages(data.pages);
    }).catch((e) => { if (!controller.signal.aborted) setError(errorText(e)); });
    return () => controller.abort();
  }, [url, generation]);
  useEffect(() => {
    if (focusedPage != null && pages) refs.current[focusedPage]?.scrollIntoView({ behavior: focusNonce ? "smooth" : "instant", block: "start" });
  }, [focusedPage, focusNonce, pages]);
  if (error) return <Alert severity="error" sx={{ m: 3 }}>Could not preview {file.name}. {error}</Alert>;
  if (pages === null) return <Box sx={{ display: "grid", placeItems: "center", py: 10 }}><CircularProgress /></Box>;
  return (
    <Box sx={{ py: 3, px: 2 }}>
      {Array.from({ length: pages }, (_, i) => i + 1).map((p) => (
        <Box key={p} ref={(el: HTMLDivElement | null) => { refs.current[p] = el; }} sx={{ width: previewWidth(zoom), mx: "auto", mb: 2, scrollMarginTop: 16 }}>
          <PdfPage src={submissionFileURL(`${url}/pages/${p}`, generation)} page={p} marks={marks.filter((m) => m.mark.page === p)} draw={draw}
            highlighted={focusPage?.page === p ? focusPage.nonce : 0} onMark={onMark} onDraw={(b) => onDraw(p, b)} />
          <Typography variant="caption" color="text.secondary" sx={{ display: "block", textAlign: "center", mt: 0.5 }}>Page {p} of {pages}</Typography>
        </Box>
      ))}
    </Box>
  );
}

function PdfPage({ src, page, marks, draw, highlighted, onMark, onDraw }: {
  src: string; page: number; marks: Mark[]; draw: boolean; highlighted: number; onMark: (m: Mark) => void; onDraw: (b: Bounds) => void;
}) {
  const [loaded, setLoaded] = useState(false);
  const [failed, setFailed] = useState(false);
  const [drag, setDrag] = useState<{ x0: number; y0: number; x1: number; y1: number } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const pins = marks.filter((m) => !m.mark.bounds);
  const frac = (e: React.PointerEvent) => {
    const r = box.current!.getBoundingClientRect();
    return { x: Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)), y: Math.max(0, Math.min(1, (e.clientY - r.top) / r.height)) };
  };
  const finish = () => {
    if (!drag) return;
    const b = { left: Math.min(drag.x0, drag.x1), top: Math.min(drag.y0, drag.y1), right: Math.max(drag.x0, drag.x1), bottom: Math.max(drag.y0, drag.y1) };
    setDrag(null);
    if (b.right - b.left > 0.01 && b.bottom - b.top > 0.008) onDraw(b);
  };
  if (failed) return <Alert severity="error">Could not render page {page}.</Alert>;
  return (
    <Paper elevation={3} ref={box} sx={{ position: "relative", borderRadius: 1, overflow: "hidden", cursor: draw ? "crosshair" : "default", lineHeight: 0,
      outline: highlighted ? 3 : 0, outlineColor: "primary.main", outlineStyle: "solid", transition: "outline .3s" }}
      onPointerDown={(e) => { if (!draw || !loaded) return; const p = frac(e); (e.target as Element).setPointerCapture(e.pointerId); setDrag({ x0: p.x, y0: p.y, x1: p.x, y1: p.y }); }}
      onPointerMove={(e) => { if (drag) { const p = frac(e); setDrag({ ...drag, x1: p.x, y1: p.y }); } }}
      onPointerUp={finish} onPointerCancel={() => setDrag(null)}>
      <img src={src} alt={`Page ${page}`} loading="lazy" onLoad={() => setLoaded(true)} onError={() => setFailed(true)} draggable={false}
        style={{ width: "100%", display: "block", userSelect: "none", aspectRatio: loaded ? undefined : "0.77", opacity: loaded ? 1 : 0, transition: "opacity .25s" }} />
      {!loaded && <Skeleton variant="rectangular" sx={{ position: "absolute", inset: 0, height: "100%" }} />}
      {loaded && (
        <AnimatePresence>
          {marks.filter((m) => m.mark.bounds).map((m) => <MarkBox key={`${m.question}-${m.position}-${m.pending}`} mark={m} onClick={() => onMark(m)} />)}
        </AnimatePresence>
      )}
      {loaded && pins.length > 0 && (
        <Box sx={{ position: "absolute", top: 8, right: 8, display: "flex", flexDirection: "column", gap: 0.5, alignItems: "flex-end", lineHeight: 1.4 }}>
          {pins.map((m) => (
            <Tooltip key={`${m.question}-${m.position}`} title={<MarkTip m={m} />} placement="left">
              <Chip size="small" icon={<CommentRounded />} label={markTitle(m)} onClick={() => onMark(m)}
                color={m.mark.deducted && m.mark.deducted > 0 ? "warning" : "success"} sx={{ boxShadow: 2, opacity: m.pending ? 0.75 : 1 }} />
            </Tooltip>
          ))}
        </Box>
      )}
      {drag && (
        <Box sx={{ position: "absolute", border: 2, borderColor: "primary.main", bgcolor: (t) => alpha(t.palette.primary.main, 0.15), borderRadius: 0.5, pointerEvents: "none",
          left: `${Math.min(drag.x0, drag.x1) * 100}%`, top: `${Math.min(drag.y0, drag.y1) * 100}%`,
          width: `${Math.abs(drag.x1 - drag.x0) * 100}%`, height: `${Math.abs(drag.y1 - drag.y0) * 100}%` }} />
      )}
    </Paper>
  );
}

function MarkTip({ m }: { m: Mark }) {
  return (
    <Box sx={{ lineHeight: 1.45 }}>
      <Typography sx={{ fontWeight: 700 }} variant="subtitle2">{markTitle(m)}{m.pending ? " · drafting" : ""}</Typography>
      {m.mark.note && <Typography variant="body2" sx={{ whiteSpace: "pre-wrap" }}>{m.mark.note}</Typography>}
      {m.mark.quote && <Typography variant="caption" sx={{ display: "block", mt: 0.5, opacity: 0.8 }}>“{m.mark.quote}”</Typography>}
    </Box>
  );
}

function MarkBox({ mark: m, onClick }: { mark: Mark; onClick: () => void }) {
  const b = m.mark.bounds!;
  const deducted = !!m.mark.deducted && m.mark.deducted > 0;
  return (
    <Tooltip title={<MarkTip m={m} />} placement="top" arrow>
      <motion.div initial={{ opacity: 0, scale: 0.9 }} animate={{ opacity: 1, scale: 1 }} exit={{ opacity: 0 }} onClick={onClick}
        style={{ position: "absolute", left: `${b.left * 100}%`, top: `${b.top * 100}%`, width: `${(b.right - b.left) * 100}%`, height: `${(b.bottom - b.top) * 100}%`, cursor: "pointer" }}>
        <Box sx={(t) => {
          const c = deducted ? t.palette.warning.main : t.palette.success.main;
          return { width: "100%", height: "100%", borderRadius: 0.75, bgcolor: alpha(c, 0.16), border: `2px ${m.pending ? "dashed" : "solid"} ${alpha(c, 0.85)}`,
            transition: "background-color .15s", "&:hover": { bgcolor: alpha(c, 0.3) } };
        }} />
        <Box sx={(t) => ({ position: "absolute", top: -11, left: -2, px: 0.75, borderRadius: 1, fontSize: 11, fontWeight: 700, lineHeight: "18px", whiteSpace: "nowrap",
          bgcolor: deducted ? t.palette.warning.main : t.palette.success.main, color: deducted ? t.palette.warning.contrastText : t.palette.success.contrastText })}>
          {markTitle(m)}
        </Box>
      </motion.div>
    </Tooltip>
  );
}
