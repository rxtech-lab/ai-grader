import { useEffect, useState } from "react";
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from "@mui/material";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { errorText } from "../api/client";
import { useFeedback } from "./Feedback";

export type BuildInfo = { version: string; commit: string; channel: string; build: number; notesVersion: string; notes: string };

function ReleaseNotes({ notes, version }: { notes: string; version: string }) {
  const base = `https://github.com/rxtech-lab/ai-grader/blob/${encodeURIComponent(version || "main")}/`;
  const webURL = (value: string | undefined, relativeTo: string) => {
    const url = value && URL.canParse(value, relativeTo) ? new URL(value, relativeTo) : undefined;
    return url && ["https:", "http:"].includes(url.protocol) && !url.username && !url.password ? url.href : undefined;
  };
  return <Box component="article" aria-label="Bundled release notes" className="markdown" sx={{
    minWidth: 0, overflowX: "auto", overflowWrap: "anywhere", lineHeight: 1.6,
    "& > :first-child": { mt: 0 }, "& > :last-child": { mb: 0 },
    "& h1": { typography: "h5" }, "& h2": { typography: "h6" }, "& h3, & h4, & h5, & h6": { typography: "subtitle1", fontWeight: 600 },
    "& a": { color: "primary.main" }, "& img": { maxWidth: "100%", height: "auto" },
    "& blockquote": { m: 0, px: 2, borderLeft: 3, borderColor: "divider" },
  }}>
    <Markdown remarkPlugins={[remarkGfm]} skipHtml components={{
      a: ({ href, children, title }) => {
        const link = webURL(href, base);
        return link ? <a href={link} title={title} target="_blank" rel="noopener noreferrer">{children}</a> : <>{children}</>;
      },
      img: ({ src, alt, title }) => {
        const image = webURL(typeof src === "string" ? src : undefined, base.replace("/blob/", "/raw/"));
        return image ? <img src={image} alt={alt || ""} title={title} loading="lazy" referrerPolicy="no-referrer" /> : <>{alt}</>;
      },
    }}>{notes}</Markdown>
  </Box>;
}

export function AboutDialog({ onClose, notesOnly = false }: { onClose: () => void; notesOnly?: boolean }) {
  const [record, setRecord] = useState<BuildInfo>();
  const [err, setErr] = useState("");
  const [update, setUpdate] = useState({ updateAvailable: false, checkSupported: false, canCheck: false });
  const feedback = useFeedback();
  useEffect(() => { fetch("/api/build").then(r => r.json()).then(setRecord).catch(e => setErr(errorText(e))); }, []);
  useEffect(() => {
    const bridge = window.graderDesktop;
    if (!bridge) return;
    let live = true;
    const refresh = () => bridge.about().then(v => { if (live) setUpdate(v); }).catch(() => {});
    refresh(); const id = window.setInterval(refresh, 2000);
    return () => { live = false; clearInterval(id); };
  }, []);
  const close = async () => {
    try { if (window.graderDesktop) await window.graderDesktop.acknowledge(); onClose(); }
    catch (e) { setErr(errorText(e)); }
  };
  return <Dialog open onClose={close} fullWidth maxWidth="sm"><DialogTitle>{notesOnly ? "Release notes" : "About AI Grader"}</DialogTitle>
    <DialogContent><Stack spacing={2}>
      {err && <Alert severity="error">{err}</Alert>}
      {record && <><Typography variant="h6">{record.version}</Typography>
        <Typography variant="body2" color="text.secondary">{record.channel} · Build {record.build} · {record.commit.slice(0, 12)}</Typography>
        {record.notesVersion && <Typography variant="subtitle2">Release notes for {record.notesVersion}</Typography>}
        {record.notes.trim() ? <ReleaseNotes notes={record.notes} version={record.notesVersion} />
          : <Typography>No release notes were published for this build.</Typography>}</>}
    </Stack></DialogContent>
    <DialogActions>{!notesOnly && update.checkSupported && <Button disabled={!update.canCheck} onClick={() => feedback.run("Checking for updates…", () => window.graderDesktop!.checkForUpdates())}>Check for Updates…</Button>}
      {update.updateAvailable && <Button variant="contained" disabled={update.canCheck === false} onClick={() => feedback.run("Preparing update…", () => window.graderDesktop!.update())}>Install update</Button>}
      <Button onClick={close}>{notesOnly ? "Continue" : "Close"}</Button></DialogActions>
  </Dialog>;
}
