import { useEffect, useRef, useState } from "react";
import {
  Alert, Backdrop, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle,
  Divider, FormControlLabel, List, ListItem, ListItemButton, ListItemText, MenuItem, Stack, Switch, TextField, Typography, useMediaQuery,
} from "@mui/material";
import { containers, type ContainerDiagnostics, type ContainerSettings, type GradingAttempt } from "../api/containers";
import { errorText } from "../api/client";
import { ContainerLogContent } from "./ContainerLogDialog";

type Screen = "overview" | "configure" | "disable" | "log";
const digestStyle = { overflowWrap: "anywhere", color: "text.secondary", fontFamily: "ui-monospace, Menlo, monospace", fontSize: ".8rem" };

export function ContainersDialog({ open, onClose, allowConfigure = true }: {
  open: boolean; onClose: () => void; allowConfigure?: boolean;
}) {
  const narrow = useMediaQuery("(max-width:600px)");
  const [screen, setScreen] = useState<Screen>("overview");
  const [report, setReport] = useState<ContainerDiagnostics | null>(null);
  const [draft, setDraft] = useState<ContainerSettings | null>(null);
  const [tested, setTested] = useState("");
  const [selected, setSelected] = useState<GradingAttempt | null>(null);
  const [error, setError] = useState("");
  const [pollError, setPollError] = useState("");
  const [busy, setBusy] = useState("");
  const activity = useRef(false);
  const trigger = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (!open) {
      setScreen("overview"); setDraft(null); setSelected(null); setError(""); setPollError(""); setTested(""); setReport(null);
    }
  }, [open]);
  useEffect(() => {
    if (!open || screen !== "overview") return;
    let closed = false;
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        const next = await containers.diagnostics();
        if (!closed && !activity.current) { setReport(next); setPollError(""); }
      } catch (err) {
        if (!closed) setPollError(errorText(err));
      } finally {
        if (!closed) timer = setTimeout(poll, 1200);
      }
    }
    void poll();
    return () => { closed = true; clearTimeout(timer); };
  }, [open, screen]);
  useEffect(() => {
    if (open && screen === "overview" && trigger.current) {
      const opener = document.getElementById(trigger.current.id);
      opener?.focus();
      trigger.current = null;
    }
  }, [open, screen]);

  function edit<K extends keyof ContainerSettings>(key: K, value: ContainerSettings[K]) {
    setDraft(d => d && { ...d, [key]: value });
    setTested(""); setError("");
  }
  function back() { setError(""); setPollError(""); setScreen("overview"); }
  async function action(label: string, run: () => Promise<void>) {
    if (activity.current) return;
    activity.current = true;
    setBusy(label); setError("");
    try { await run(); } catch (err) { setError(errorText(err)); }
    finally { setBusy(""); activity.current = false; }
  }
  function save(cancelActive: boolean) {
    if (!draft) return;
    void action("Applying execution settings…", async () => {
      setReport(await containers.configure(draft, cancelActive));
      back();
    });
  }
  function openLog(attempt: GradingAttempt, opener: HTMLElement) {
    trigger.current = opener; setSelected(attempt); setScreen("log");
  }
  const label = (attempt: GradingAttempt) => [attempt.student, attempt.homework].filter(Boolean).join(" · ") || "Unused container";
  const canEdit = allowConfigure || report?.settings.enabled;
  return <Dialog open={open} onClose={busy ? undefined : onClose} fullWidth maxWidth="md" fullScreen={narrow}
    aria-labelledby={screen === "log" ? "container-log-title" : "containers-title"}
    slotProps={{ paper: { sx: { height: narrow || window.graderDesktop ? "100%" : "min(82vh, 780px)", position: "relative" } } }}>
    {screen === "log" && selected ? <ContainerLogContent id={selected.id} title={label(selected)} onClose={back} back /> : <>
      <DialogTitle id="containers-title">{screen === "configure" ? "Execution settings" : screen === "disable" ? "Disable execution?" : "Containers"}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          {error && <Alert severity="error">{error}</Alert>}
          {screen === "overview" && pollError && <Alert severity="warning">{pollError}</Alert>}
          {screen === "overview" && (!report ? <CircularProgress aria-label="Loading container diagnostics" /> : <>
            <Stack direction="row" useFlexGap sx={{ alignItems: "center", justifyContent: "space-between", gap: 1, flexWrap: "wrap" }}>
              <Box><Typography variant="h6">{report.settings.runtime === "container" ? "Apple container" : "Docker"}</Typography>
                <Typography color="text.secondary">{report.runtimeHealth || (report.settings.enabled ? "Enabled" : "Execution disabled")}</Typography></Box>
              <Chip color={report.admitting ? "success" : "warning"} variant="outlined"
                label={report.admitting ? "Grading available" : "Grading paused"} />
            </Stack>
            {report.detail && <Alert severity={report.phase === "blocked" ? "error" : "info"}
              action={report.phase === "blocked" && <Button color="inherit" onClick={() => void action("Retrying container cleanup…", async () => {
                setReport(await containers.retry());
              })}>Retry</Button>}>{report.detail}</Alert>}
            {report.settings.enabled && <Box>
              <Typography variant="body2">{report.settings.image}</Typography>
              {report.digest && <Typography sx={digestStyle}>{report.digest}</Typography>}
            </Box>}
            {canEdit && <Box><Button variant="outlined" id="configure-container-execution" onClick={e => {
              trigger.current = e.currentTarget; setDraft({ ...report.settings }); setTested(""); setError(""); setScreen("configure");
            }}>Configure execution</Button></Box>}
            <Divider />
            <Box><Typography variant="subtitle1">Live containers</Typography>
              {report.resources.length ? <List dense disablePadding>{report.resources.map(r => {
                const a = report.attempts.find(item => item.id === r.attemptId);
                return <ListItem key={r.id} disableGutters secondaryAction={<Chip size="small" label={r.status} />}>
                  <ListItemText sx={{ mr: 11, overflowWrap: "anywhere" }} primary={a ? label(a) : r.image || "Recovering container"}
                    secondary={r.digest || r.runtime} /></ListItem>;
              })}</List> : <Typography color="text.secondary" variant="body2">No live containers.</Typography>}
            </Box>
            <Box><Typography variant="subtitle1">Grading attempts</Typography>
              {report.attempts.length ? <List disablePadding>{report.attempts.map(a => (
                <ListItemButton key={a.id} id={`container-attempt-${a.id}`} onClick={e => openLog(a, e.currentTarget)}
                  aria-label={`Container log for ${label(a)}`}>
                  <ListItemText sx={{ overflowWrap: "anywhere" }} primary={label(a)}
                    secondary={`${new Date(a.startedAt).toLocaleString()} · ${a.status}`} />
                </ListItemButton>
              ))}</List> : <Typography color="text.secondary" variant="body2">No grading attempts yet.</Typography>}
            </Box>
          </>)}
          {screen === "configure" && draft && <>
            <FormControlLabel control={<Switch checked={draft.enabled} onChange={e => edit("enabled", e.target.checked)}
              disabled={!allowConfigure && !draft.enabled} />} label="Run student code in grading containers" />
            <TextField select label="Container runtime" value={draft.runtime} onChange={e => edit("runtime", e.target.value)}>
              <MenuItem value="docker">Docker</MenuItem>
              <MenuItem value="container">Apple container</MenuItem>
            </TextField>
            <TextField label="Grading image" value={draft.image} autoComplete="off" onChange={e => edit("image", e.target.value)}
              helperText="Use an image available in the selected runtime." />
            <TextField type="number" label="Maximum live containers" value={draft.capacity || ""} onChange={e => edit("capacity", Number(e.target.value))}
              slotProps={{ htmlInput: { min: 1, max: 16, step: 1 } }} />
            <Box><Button variant="outlined" disabled={!draft.image.trim()} onClick={() =>
              void action("Testing the grading image…", async () => setTested((await containers.test(draft)).digest))}>Test availability</Button></Box>
            {tested && <Alert severity="success">Image available<Typography sx={digestStyle}>{tested}</Typography></Alert>}
          </>}
          {screen === "disable" && <Typography>There is grading in progress. Let the active attempts finish or cancel them now. Grader will remove their containers and continue with execution disabled.</Typography>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ flexWrap: "wrap", rowGap: 1 }}>
        {screen === "overview" && <Button onClick={onClose}>Close</Button>}
        {screen === "configure" && <>
          <Button onClick={back}>Cancel</Button>
          <Button variant="contained" disabled={!draft || !draft.image.trim() || !Number.isInteger(draft.capacity) || draft.capacity < 1 || draft.capacity > 16}
            onClick={() => { if (report?.settings.enabled && !draft?.enabled && report.active) setScreen("disable"); else save(false); }}>Save</Button>
        </>}
        {screen === "disable" && <>
          <Button autoFocus onClick={() => setScreen("configure")}>Back</Button>
          <Button color="error" onClick={() => save(true)}>Cancel active attempts</Button>
          <Button variant="contained" onClick={() => save(false)}>Finish active attempts</Button>
        </>}
      </DialogActions>
    </>}
    <Backdrop open={!!busy} sx={{ position: "absolute", zIndex: 1, color: "common.white", gap: 2 }}>
      <CircularProgress color="inherit" size={24} /><Typography role="status">{busy}</Typography>
    </Backdrop>
  </Dialog>;
}
