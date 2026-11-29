import { useEffect, useRef, useState } from "react";
import { Alert, Box, CircularProgress, Paper } from "@mui/material";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { errorText, submissionFileURL } from "../api/client";
import type { SubmissionFile } from "../api/types";
import { markTitle, type Mark } from "./annotations";
import type { Focus } from "./SubmissionViewer";

const monospace = "ui-monospace, SFMono-Regular, Menlo, monospace";
const markdownOrigin = "https://submission.invalid";

export function previewWidth(zoom: number) {
  return `min(${900 * zoom}px, ${100 * zoom}%)`;
}

export function isMarkdown(file: string) {
  return /\.(?:md|markdown)$/i.test(file);
}

export function TextPreview({ base, generation, file, files, zoom, markdown, marks, selecting, focus, onMark, onSelect }: {
  base: string; generation: number; file: SubmissionFile; files: SubmissionFile[]; zoom: number; markdown: boolean;
  marks: Mark[]; selecting: boolean; focus: Focus | null;
  onMark?: (mark: Mark) => void; onSelect: (start: number, quote: string) => void;
}) {
  const url = submissionFileURL(`${base}/${file.id}/text`, generation);
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState("");
  const source = useRef<HTMLPreElement>(null);
  const textStart = focus?.textStart;
  const focusNonce = focus?.nonce;
  useEffect(() => {
    const controller = new AbortController();
    fetch(url, { signal: controller.signal }).then(async (res) => {
      if (!res.ok) throw new Error((await res.text()).trim() || `Preview unavailable (HTTP ${res.status})`);
      setText(await res.text());
    }).catch((e) => { if (!controller.signal.aborted) setError(errorText(e)); });
    return () => controller.abort();
  }, [url]);
  useEffect(() => {
    if (textStart != null) {
      source.current?.querySelector(`[data-mark-start~="${textStart}"]`)?.scrollIntoView({ behavior: focusNonce ? "smooth" : "instant", block: "center" });
    }
  }, [textStart, focusNonce, text, markdown]);

  if (error) return <Alert severity="error" sx={{ m: 3 }}>{error}</Alert>;
  if (text === null) return <Box sx={{ display: "grid", placeItems: "center", py: 10 }}><CircularProgress /></Box>;

  const selectText = () => {
    const pre = source.current;
    const selection = window.getSelection();
    if (!selecting || !pre || !selection?.rangeCount || selection.isCollapsed) return;
    const range = selection.getRangeAt(0);
    if (!pre.contains(range.startContainer) || !pre.contains(range.endContainer)) return;
    const prefix = range.cloneRange();
    prefix.selectNodeContents(pre);
    prefix.setEnd(range.startContainer, range.startOffset);
    const start = prefix.toString().length;
    const raw = range.toString();
    const quote = raw.trim();
    if (!quote) return;
    selection.removeAllRanges();
    onSelect(start + raw.length - raw.trimStart().length, quote);
  };
  const resolveAttachment = (target: string) => {
    try {
      const source = file.key.split("/").map(encodeURIComponent).join("/");
      const resolved = new URL(target, `${markdownOrigin}/${source}`);
      if (resolved.origin !== markdownOrigin) return;
      const key = decodeURIComponent(resolved.pathname.slice(1));
      return files.find((f) => f.key === key);
    } catch {
      return undefined;
    }
  };

  return (
    <Box sx={{ py: 3, px: 2 }}>
      <Paper component="article" aria-label={file.name} elevation={3}
        sx={{ width: previewWidth(zoom), mx: "auto", aspectRatio: "1 / 1.294", boxSizing: "border-box",
          borderRadius: 1, bgcolor: "#fff", color: "#20242c", p: `min(${64 * zoom}px, ${6 * zoom}%)`,
          fontSize: (markdown ? 16 : 14) * zoom, lineHeight: 1.6, overflowWrap: "anywhere" }}>
        {markdown ? (
          <Box sx={{
            "& > :first-child": { mt: 0 },
            "& > :last-child": { mb: 0 },
            "& a": { color: "#175499" },
            "& img": { maxWidth: "100%", height: "auto" },
            "& code": { fontFamily: monospace, fontSize: "0.88em" },
            "& pre": { bgcolor: "#f2f4f7", p: "0.8em", borderRadius: 1, overflowX: "auto" },
            "& blockquote": { borderLeft: "3px solid #c4ccd8", ml: 0, pl: "1em", color: "#4d5665" },
            "& table": { borderCollapse: "collapse", width: "100%" },
            "& th, & td": { border: "1px solid #c4ccd8", px: "0.6em", py: "0.3em" },
            "& th": { bgcolor: "#f2f4f7" },
          }}>
            <Markdown remarkPlugins={[remarkGfm]} skipHtml components={{
              a: ({ children, href }) => {
                if (href?.startsWith("#")) return <a href={href}>{children}</a>;
                const attachment = href && resolveAttachment(href);
                const link = attachment ? submissionFileURL(`${base}/${attachment.id}`, generation) : href && /^(https?:\/\/|mailto:)/i.test(href) ? href : undefined;
                return link ? <a href={link} target="_blank" rel="noreferrer">{children}</a> : <>{children}</>;
              },
              img: ({ src, alt, title }) => {
                const attachment = src && resolveAttachment(src);
                if (attachment && attachment.kind === "image") return <img src={submissionFileURL(`${base}/${attachment.id}`, generation)} alt={alt} title={title} loading="lazy" />;
                return src && /^https?:\/\//i.test(src) ? <a href={src} target="_blank" rel="noreferrer">{alt || "View image"}</a> : <>{alt}</>;
              },
            }}>{text}</Markdown>
          </Box>
        ) : (
          <Box component="pre" ref={source} onPointerUp={() => selectText()} tabIndex={selecting ? 0 : undefined}
            onKeyUp={(e) => { if (e.key === "Enter") selectText(); }}
            sx={{ m: 0, fontFamily: file.kind === "document" ? "inherit" : monospace, fontSize: "inherit", whiteSpace: "pre-wrap", tabSize: 4,
              cursor: selecting ? "text" : undefined }}>
            {highlightedText(text, marks, focus, selecting ? undefined : onMark)}
          </Box>
        )}
      </Paper>
    </Box>
  );
}

function highlightedText(text: string, marks: Mark[], focus: Focus | null, onMark?: (mark: Mark) => void) {
  const ranges = marks.flatMap((mark) => {
    const { textStart: start, quote } = mark.mark;
    if (start == null || !quote || text.slice(start, start + quote.length) !== quote) return [];
    return [{ start, end: start + quote.length, mark }];
  });
  if (ranges.length === 0) return text;
  // Split at every boundary so intersecting marks preserve the selectable source text.
  const edges = [...new Set([0, text.length, ...ranges.flatMap(({ start, end }) => [start, end])])].sort((a, b) => a - b);
  return edges.slice(0, -1).map((start, i) => {
    const content = text.slice(start, edges[i + 1]);
    const covering = ranges.filter((r) => r.start <= start && r.end > start);
    if (covering.length === 0) return <span key={start}>{content}</span>;
    const editable = onMark && covering.find(({ mark }) => !mark.pending);
    const focused = covering.some((r) => r.start === focus?.textStart);
    return (
      <Box component="mark" key={start} data-mark-start={covering.map((r) => r.start).join(" ")}
        title={covering.map(({ mark }) => [markTitle(mark), mark.mark.note].filter(Boolean).join(" — ")).join("\n")}
        role={editable ? "button" : undefined} tabIndex={editable ? 0 : undefined}
        onClick={editable ? () => onMark(editable.mark) : undefined}
        onKeyDown={editable ? (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onMark(editable.mark); } } : undefined}
        sx={{ color: "inherit", bgcolor: covering.some(({ mark }) => (mark.mark.deducted ?? 0) > 0) ? "#ffe0a3" : "#c8edd9",
          outline: focused ? "2px solid #2757c6" : undefined, borderRadius: 0.5, cursor: editable ? "pointer" : "inherit" }}>
        {content}
      </Box>
    );
  });
}
