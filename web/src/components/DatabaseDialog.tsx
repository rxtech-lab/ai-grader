import { useEffect, useRef, useState } from "react";
import { Alert, Backdrop, Box, Button, Checkbox, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, MenuItem, Stack, TextField, Typography } from "@mui/material";
import { database, names, profileLabel, type DatabaseState, type Driver, type Probe, type Profile } from "../api/database";
import { browserHandoff, verifyPasskey } from "../api/passkeys";
import { errorText } from "../api/client";
import { useFeedback } from "./Feedback";

const blank = (): Profile => ({ kind: "sqlite", location: "", token: "" });
function report(p: Probe) {
  if (p.kind === "empty") return p.missing ? "Valid destination. The SQLite file will be created when you save." : "This database is empty.";
  if (p.kind === "unrelated") return "This database contains a different schema. Choose another database.";
  if (p.kind === "permissions") return "The account has insufficient permission to inspect or use this database.";
  return `Gradebook schema ${p.version} · ${p.classes ?? 0} classes · ${p.students ?? 0} students · ${p.homeworks ?? 0} homework · ${p.grades ?? 0} grades`;
}
const hints: Record<string, string> = { register: "Create a passkey", stage: "Verify your passkey", confirm: "Confirm the passkey can reopen saved connections", unlock: "Unlock saved connections" };

export function DatabaseDialog({ state, onClose, onState }: { state: DatabaseState; onClose: () => void; onState: (s: DatabaseState) => void }) {
  const initial = state.state === "Locked" && !state.unlocked ? "locked" : state.profiles?.length || state.active ? "profiles" : "form";
  const [view, setView] = useState<"locked" | "profiles" | "form" | "reset" | "browser">(initial);
  const [draft, setDraft] = useState<Profile>(blank);
  const [tested, setTested] = useState<Probe>();
  const [create, setCreate] = useState(false);
  const [error, setError] = useState(state.error || "");
  const [busy, setBusy] = useState("");
  const [source, setSource] = useState("");
  const [edit, setEdit] = useState(false);
  const stop = useRef<AbortController | null>(null);
  const feedback = useFeedback();
  useEffect(() => () => stop.current?.abort(), []);
  const change = (p: Profile) => { setDraft(p); setTested(undefined); setCreate(false); setError(""); };
  const work = async (title: string, operation: () => Promise<void>) => {
    setBusy(title); setError("");
    try { await operation(); } catch (e) { setError(errorText(e)); } finally { setBusy(""); }
  };
  const unlock = async () => {
    if (window.graderDesktop) {
      const controller = new AbortController();
      stop.current = controller;
      setBusy("Waiting for your system browser");
      try { await browserHandoff(controller.signal); } finally { stop.current = null; }
    } else { await verifyPasskey(undefined, action => setBusy(hints[action])); }
    const fresh = await database.state();
    onState(fresh);
    return fresh;
  };
  const useProfile = async (key: string) => { setBusy("Opening gradebook"); onState(await database.activate(state.generation, { key })); onClose(); };
  const unlockAndOpen = () => work("Unlocking saved connections", async () => {
    const before = await database.state();
    const s = before.unlocked ? before : await unlock();
    if (s.state === "Ready") { onState(s); onClose(); return; }
    if (s.active) {
      setView("profiles");
      try { await useProfile(s.active); } catch (e) { onState(await database.state()); throw e; }
    } else { setView("form"); }
  });
  const check = async () => { const p = await database.probe(draft); setTested(p); return p; };
  const save = () => work("Testing connection", async () => {
    const p = await check();
    if (p.kind === "empty" && !create || p.kind !== "recognized" && p.kind !== "empty") return;
    let current = await database.state();
    if (current.generation !== state.generation) throw new Error("The active gradebook changed. Close this draft and reopen Database.");
    if (!current.unlocked) current = await unlock();
    setBusy("Migrating and opening gradebook");
    onState(await database.activate(current.generation, { profile: draft, create }));
    feedback.toast(source ? `Encrypted save verified. Remove the plaintext database fields from ${source}.` : "Gradebook connected");
    onClose();
  });
  const chooseFile = (newFile: boolean) => work("Choosing SQLite file", async () => {
    const path = await window.graderDesktop!.pickSQLite(newFile);
    if (path) change({ ...draft, location: path });
  });
  const reset = () => work("Deleting saved connections", async () => {
    onState(await database.reset(state.generation));
    setSource(""); setEdit(false); change(blank()); setView("form");
    feedback.toast("Saved connections deleted");
  });
  const locked = view === "locked";
  const title = view === "browser" ? "Unlock in a supported browser" : view === "reset" ? "Delete saved connections?" : locked ? "Unlock saved connections" : view === "profiles" ? "Database connections" : edit ? "Edit connection" : "Set up a database";
  return <Dialog open onClose={() => { if (!busy && view !== "reset") onClose(); }} fullWidth maxWidth="sm" aria-labelledby="database-title">
    <DialogTitle id="database-title">{title}</DialogTitle>
    <DialogContent><Stack spacing={2} sx={{ pt: 1 }}>
      {error && <Alert severity="error" role="alert">{error}</Alert>}
      {locked && <><Typography>Use the passkey you enrolled to open your saved gradebooks.</Typography>
        {!window.graderDesktop && <Typography color="text.secondary">If this browser cannot use your passkey, open <b>{location.origin}</b> in the browser where you enrolled it.</Typography>}</>}
      {view === "browser" && <><Typography>Open this address in the browser that has your passkey, then choose Retry unlock.</Typography>
        <TextField label="Local Grader address" value={location.origin} slotProps={{ input: { readOnly: true } }} onFocus={e => e.target.select()} /></>}
      {view === "reset" && <Typography>Deleting saved connections removes the details this app uses to open your gradebooks. You’ll need to enter them again. Your gradebooks stay where they are.</Typography>}
      {view === "profiles" && <>
        {state.state === "Connection failed" && <Typography>Choose a connection to retry, or edit its details.</Typography>}
        {(state.profiles || []).map(key => <Box key={key} sx={{ display: "flex", alignItems: "center", gap: 1, flexWrap: "wrap" }}>
          <Typography sx={{ flexGrow: 1 }}>{profileLabel(key)} {state.active === key && state.state === "Ready" ? "· Active" : ""}</Typography>
          <Button onClick={() => work("Opening connection details", async () => { change(await database.edit(key)); setSource(""); setEdit(true); setView("form"); })}>Edit connection</Button>
          <Button onClick={() => work("Opening gradebook", () => useProfile(key))} disabled={state.active === key && state.state === "Ready"}>Use</Button>
        </Box>)}
        <Button onClick={() => { change(blank()); setEdit(false); setSource(""); setView("form"); }}>Add connection</Button></>}
      {view === "form" && <>
        <TextField select label="Database type" value={draft.kind} onChange={e => { change({ kind: e.target.value as Driver, location: "" }); setSource(""); }}>
          {Object.entries(names).map(([key, label]) => <MenuItem value={key} key={key}>{label}</MenuItem>)}
        </TextField>
        <TextField label={draft.kind === "sqlite" ? "SQLite file path" : draft.kind === "turso" ? "Turso URL" : "PostgreSQL connection string"}
          value={draft.location} onChange={e => change({ ...draft, location: e.target.value })} type={draft.kind === "postgres" ? "password" : "text"}
          autoComplete="off" helperText={draft.kind === "sqlite" ? "Enter the path on the computer running Grader." : draft.kind === "postgres" ? "Include your database and TLS settings, such as sslmode=verify-full." : "Use the database URL supplied by Turso."} />
        {draft.kind === "sqlite" && <Stack direction="row" sx={{ gap: 1, flexWrap: "wrap" }}>
          {window.graderDesktop && <><Button onClick={() => chooseFile(false)}>Choose existing file</Button><Button onClick={() => chooseFile(true)}>Choose new destination</Button></>}
          {state.detected && <Button onClick={() => change({ kind: "sqlite", location: state.detected! })}>Use detected grader.db</Button>}</Stack>}
        {draft.kind === "turso" && <TextField label="Authentication token" type="password" autoComplete="off" value={draft.token || ""} onChange={e => change({ ...draft, token: e.target.value })} />}
        {state.legacy && !edit && <Button sx={{ alignSelf: "flex-start" }} onClick={() => work("Importing database fields", async () => {
          change(await database.legacy()); setSource(state.legacy!);
        })}>Import legacy connection</Button>}
        {source && <Alert severity="info">The original database fields are still in {source}. Remove them after the encrypted save succeeds.</Alert>}
        {tested && <Alert severity={tested.kind === "recognized" ? "success" : tested.kind === "empty" ? "info" : "warning"}>{report(tested)}</Alert>}
        {tested?.kind === "empty" && <FormControlLabel control={<Checkbox checked={create} onChange={e => setCreate(e.target.checked)} />} label="Create a gradebook at this destination" />}
      </>}
    </Stack></DialogContent>
    <DialogActions sx={{ flexWrap: "wrap", gap: 1 }}>
      {view === "reset" ? <><Button key="cancel-reset" autoFocus variant="outlined" onClick={() => { setError(""); setView("locked"); }}>Cancel</Button><Button color="error" onClick={reset}>Delete saved connections</Button></> : <>
        <Button onClick={onClose}>Close</Button>
        {view === "browser" && <Button onClick={() => setView("locked")}>Back to unlock</Button>}
        {locked && <><Button color="error" onClick={() => { setError(""); setView("reset"); }}>Reset saved connections</Button>
          {!window.graderDesktop && <Button onClick={() => setView("browser")}>Use another browser</Button>}
          <Button variant="contained" onClick={unlockAndOpen}>{window.graderDesktop ? "Unlock in system browser" : "Retry unlock"}</Button></>}
        {view === "form" && <><Button disabled={!draft.location} onClick={() => work("Testing connection", async () => { await check(); })}>Test connection</Button>
          <Button variant="contained" disabled={!draft.location || tested?.kind === "empty" && !create} onClick={save}>Save and use</Button></>}
      </>}
    </DialogActions>
    <Backdrop open={!!busy} sx={{ position: "absolute", zIndex: 2, color: "white", bgcolor: "rgba(0,0,0,.76)" }}>
      <Stack sx={{ alignItems: "center", gap: 2 }} role="status"><CircularProgress color="inherit"/><Typography>{busy}</Typography>
        {stop.current && <Button color="inherit" onClick={() => stop.current?.abort()}>Cancel</Button>}</Stack>
    </Backdrop>
  </Dialog>;
}

export function PasskeyPage() {
  const [ticket] = useState(() => location.hash.slice(1));
  const [message, setMessage] = useState("Continue to unlock the desktop app with your passkey.");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  useEffect(() => { history.replaceState(null, "", location.pathname); }, []);
  const go = async () => {
    setBusy(true);
    try { await verifyPasskey(ticket, action => setMessage(hints[action])); setDone(true); setMessage("Passkey verified. Return to the desktop app."); }
    catch (e) { setMessage(errorText(e) + " Start a new handoff in the desktop app to retry."); }
    finally { setBusy(false); }
  };
  return <Dialog open maxWidth="xs" fullWidth><DialogTitle>Grader passkey</DialogTitle><DialogContent><Typography role="status">{message}</Typography></DialogContent>
    <DialogActions>{!done && <Button variant="contained" disabled={busy || !ticket} onClick={go}>Use passkey</Button>}</DialogActions></Dialog>;
}
