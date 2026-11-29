import { useEffect, useState } from "react";
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from "@mui/material";
import { errorText } from "../api/client";
import { useFeedback } from "./Feedback";

export type BuildInfo = { version: string; commit: string; channel: string; build: number; notesVersion: string; notes: string };
export function AboutDialog({ onClose, notesOnly = false }: { onClose: () => void; notesOnly?: boolean }) {
  const [record, setRecord] = useState<BuildInfo>();
  const [err, setErr] = useState("");
  const [update, setUpdate] = useState(false);
  const feedback = useFeedback();
  useEffect(() => { fetch("/api/build").then(r => r.json()).then(setRecord).catch(e => setErr(errorText(e))); }, []);
  useEffect(() => {
    const bridge = window.graderDesktop;
    if (!bridge) return;
    let live = true;
    const refresh = () => bridge.about().then(v => { if (live) setUpdate(v.updateAvailable); }).catch(() => {});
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
        <Typography component="div" sx={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{record.notes || "No release notes were published for this build."}</Typography></>}
    </Stack></DialogContent>
    <DialogActions>{update && <Button variant="contained" onClick={() => feedback.run("Preparing update…", () => window.graderDesktop!.update())}>Install update</Button>}
      <Button onClick={close}>{notesOnly ? "Continue" : "Close"}</Button></DialogActions>
  </Dialog>;
}
