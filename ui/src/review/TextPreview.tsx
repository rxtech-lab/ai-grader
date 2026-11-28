import { useEffect, useState } from "react";
import { Alert, Box, CircularProgress, Paper } from "@mui/material";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { errorText } from "../api/client";
import type { SubmissionFile } from "../api/types";

const monospace = "ui-monospace, SFMono-Regular, Menlo, monospace";
const markdownOrigin = "https://submission.invalid";

export function previewWidth(zoom: number) {
  return `min(${900 * zoom}px, ${100 * zoom}%)`;
}

export function TextPreview({ base, file, files, zoom }: {
  base: string; file: SubmissionFile; files: SubmissionFile[]; zoom: number;
}) {
  const url = `${base}/${file.id}`;
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    fetch(url, { signal: controller.signal }).then(async (res) => {
      if (!res.ok) throw new Error(`Preview unavailable (HTTP ${res.status})`);
      setText(await res.text());
    }).catch((e) => { if (!controller.signal.aborted) setError(errorText(e)); });
    return () => controller.abort();
  }, [url]);

  if (error) return <Alert severity="error" sx={{ m: 3 }}>{error}</Alert>;
  if (text === null) return <Box sx={{ display: "grid", placeItems: "center", py: 10 }}><CircularProgress /></Box>;

  const markdown = /\.(?:md|markdown)$/i.test(file.key);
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
                const link = attachment ? `${base}/${attachment.id}` : href && /^(https?:\/\/|mailto:)/i.test(href) ? href : undefined;
                return link ? <a href={link} target="_blank" rel="noreferrer">{children}</a> : <>{children}</>;
              },
              img: ({ src, alt, title }) => {
                const attachment = src && resolveAttachment(src);
                if (attachment && attachment.kind === "image") return <img src={`${base}/${attachment.id}`} alt={alt} title={title} loading="lazy" />;
                return src && /^https?:\/\//i.test(src) ? <a href={src} target="_blank" rel="noreferrer">{alt || "View image"}</a> : <>{alt}</>;
              },
            }}>{text}</Markdown>
          </Box>
        ) : (
          <Box component="pre" sx={{ m: 0, fontFamily: monospace, fontSize: "inherit", whiteSpace: "pre-wrap", tabSize: 4 }}>{text}</Box>
        )}
      </Paper>
    </Box>
  );
}
