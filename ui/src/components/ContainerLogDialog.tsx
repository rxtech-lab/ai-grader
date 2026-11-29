import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Stack, Switch, Typography, useMediaQuery } from "@mui/material";
import { containers, type AttemptLog, type LogEntry } from "../api/containers";
import { errorText } from "../api/client";

const active = (status: string) => ["starting", "running"].includes(status);
const initial: AttemptLog = { entries: [], next: 0, status: "starting", truncated: false };

export function ContainerLogContent({ id, title, onClose, back = false }: {
  id: string; title: string; onClose: () => void; back?: boolean;
}) {
  const [log, setLog] = useState<AttemptLog>(initial);
  const [error, setError] = useState("");
  const [follow, setFollow] = useState(true);
  const viewport = useRef<HTMLPreElement>(null);
  useEffect(() => {
    let closed = false;
    let cursor = 0;
    let timer: ReturnType<typeof setTimeout>;
    setLog(initial);
    setError("");
    setFollow(true);
    async function poll() {
      let delay = 350;
      try {
        const batch = await containers.logs(id, cursor);
        if (closed) return;
        cursor = batch.next;
        setError("");
        setLog(previous => {
          const combined = previous.entries.concat(batch.entries);
          const clipped = combined.length > 128;
          return { ...batch, entries: clipped ? combined.slice(-128) : combined, truncated: previous.truncated || batch.truncated || clipped };
        });
        if (!active(batch.status)) return;
      } catch (err) {
        if (closed) return;
        setError(errorText(err));
        delay = 1800;
      }
      if (!closed) timer = setTimeout(poll, delay);
    }
    void poll();
    return () => { closed = true; clearTimeout(timer); };
  }, [id]);
  useLayoutEffect(() => {
    if (follow && viewport.current) viewport.current.scrollTop = viewport.current.scrollHeight;
  }, [follow, log.next]);
  const showEntry = (entry: LogEntry) => (
    <Box component="span" key={entry.seq} title={entry.stream} sx={{
      color: entry.stream.endsWith("stderr") ? "error.main" : entry.stream === "status" ? "text.secondary" : "inherit",
    }}>{entry.stream === "status" ? "\n" : ""}{entry.text}</Box>
  );
  return <>
    <DialogTitle id="container-log-title">Container log</DialogTitle>
    <DialogContent dividers sx={{ display: "flex", flexDirection: "column", gap: 1.5 }}>
      <Stack direction="row" sx={{ alignItems: "center", justifyContent: "space-between", gap: 1, flexWrap: "wrap" }}>
        <Box><Typography variant="subtitle1">{title}</Typography>
          <Typography variant="body2" color="text.secondary" role="status" sx={{ textTransform: "capitalize" }}>
            {log.status}{log.exitCode !== undefined ? ` · Exit ${log.exitCode}` : ""}
          </Typography></Box>
        <FormControlLabel control={<Switch size="small" checked={follow} onChange={e => setFollow(e.target.checked)} />} label="Follow output" />
      </Stack>
      {error && <Alert severity="warning">Reconnecting. {error}</Alert>}
      {log.truncated && <Alert severity="info">Earlier output was truncated.</Alert>}
      <Box component="pre" role="region" aria-label="Attempt output" tabIndex={0} ref={viewport}
        onScroll={e => {
          const el = e.currentTarget;
          if (follow && el.scrollTop + el.clientHeight < el.scrollHeight - 24) setFollow(false);
        }}
        sx={{ overflow: "auto", flex: 1, minHeight: 180, height: "50vh", m: 0, p: 2, borderRadius: 2,
          bgcolor: "background.default", color: "text.primary", fontFamily: "ui-monospace, Menlo, monospace",
          fontSize: "0.83rem", lineHeight: 1.55, whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
        {log.entries.length ? log.entries.map(showEntry) : active(log.status) ? "Waiting for output…" : "No execution output."}
      </Box>
    </DialogContent>
    <DialogActions><Button onClick={onClose}>{back ? "Back to containers" : "Close"}</Button></DialogActions>
  </>;
}

export function ContainerLogDialog({ attempt, onClose }: { attempt: { id: string; title: string } | null; onClose: () => void }) {
  const narrow = useMediaQuery("(max-width:600px)");
  return <Dialog open={!!attempt} onClose={onClose} fullWidth maxWidth="md" fullScreen={narrow} aria-labelledby="container-log-title"
    slotProps={{ paper: { sx: { height: narrow ? "100%" : "min(82vh, 760px)" } } }}>
    {attempt && <ContainerLogContent key={attempt.id} {...attempt} onClose={onClose} />}
  </Dialog>;
}
