import { useCallback, useEffect, useState } from "react";
import {
  Alert, Autocomplete, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle,
  FormControlLabel, IconButton, List, ListItem, ListItemIcon, ListItemText, Menu, MenuItem, Stack, Switch,
  TextField, Tooltip, Typography,
} from "@mui/material";
import RefreshRounded from "@mui/icons-material/RefreshRounded";
import DownloadRounded from "@mui/icons-material/DownloadRounded";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import Inventory2Outlined from "@mui/icons-material/Inventory2Outlined";
import { containers, type ContainerImage, type ContainerSettings, type RuntimeInfo } from "../api/containers";
import { errorText } from "../api/client";
import { useFeedback } from "./Feedback";

const mono = { fontFamily: "ui-monospace, Menlo, monospace", fontSize: ".8rem", overflowWrap: "anywhere" } as const;

function statusText(r: RuntimeInfo) {
  if (!r.supported) return "Unsupported";
  if (!r.installed) return "Not installed";
  return r.running ? "Running" : "Not running";
}

function formatDate(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString();
}

/** Runtime choice, execution settings, and local image management. */
export function ContainerSettingsPane({ allowEnable }: { allowEnable: boolean }) {
  const feedback = useFeedback();
  const [runtimes, setRuntimes] = useState<RuntimeInfo[]>([]);
  const [saved, setSaved] = useState<ContainerSettings | null>(null);
  const [draft, setDraft] = useState<ContainerSettings | null>(null);
  const [digest, setDigest] = useState("");
  const [images, setImages] = useState<ContainerImage[] | null>(null);
  const [imagesError, setImagesError] = useState("");
  const [loadError, setLoadError] = useState("");
  const [pullOpen, setPullOpen] = useState(false);
  const [menu, setMenu] = useState<{ anchor: HTMLElement; image: ContainerImage } | null>(null);

  const runtime = draft?.runtime ?? "docker";
  const current = runtimes.find((r) => r.runtime === runtime);

  const loadImages = useCallback(async (name: string) => {
    setImagesError("");
    try {
      setImages(await containers.images(name));
    } catch (err) {
      setImages([]);
      setImagesError(errorText(err));
    }
  }, []);

  const load = useCallback(async () => {
    setLoadError("");
    try {
      const [report, list] = await Promise.all([containers.diagnostics(), containers.runtimes()]);
      setSaved(report.settings);
      setDraft({ ...report.settings });
      setDigest(report.digest ?? "");
      setRuntimes(list);
      await loadImages(report.settings.runtime);
    } catch (err) {
      setLoadError(errorText(err));
    }
  }, [loadImages]);

  useEffect(() => { void load(); }, [load]);

  const edit = <K extends keyof ContainerSettings>(key: K, value: ContainerSettings[K]) =>
    setDraft((d) => d && { ...d, [key]: value });

  const changeRuntime = (name: string) => {
    edit("runtime", name);
    setImages(null);
    void loadImages(name);
  };

  const start = async () => {
    const list = await feedback.run(`Starting ${current?.name ?? runtime}…`, () => containers.startRuntime(runtime), "Service started");
    if (list) {
      setRuntimes(list);
      void loadImages(runtime);
    }
  };

  const install = async () => {
    const ok = await feedback.confirm({
      title: "Install Apple container?",
      message: "AI Grader downloads Apple’s latest signed installer from GitHub (about 170 MB), verifies Apple’s signature, and asks for your administrator password on this Mac to install it.",
      confirm: "Download and install",
    });
    if (!ok) return;
    const list = await feedback.run("Downloading and installing Apple container…", () => containers.installRuntime(runtime),
      "Apple container installed. Start the service to use it.");
    if (list) {
      setRuntimes(list);
      void loadImages(runtime);
    }
  };

  const save = async () => {
    if (!draft) return;
    const settings = { ...draft, image: draft.image.trim() };
    const report = await feedback.run(settings.enabled ? "Preparing grading image…" : "Saving container settings…", async () => {
      if (settings.enabled) await containers.ensure(settings.runtime, settings.image);
      return containers.configure(settings, false);
    }, "Container settings saved");
    if (report) {
      setSaved(report.settings);
      setDraft({ ...report.settings });
      setDigest(report.digest ?? "");
      void loadImages(report.settings.runtime);
    }
  };

  const test = async () => {
    if (!draft) return;
    const result = await feedback.run("Checking image…", () => containers.ensure(runtime, draft.image.trim()), "Image available");
    if (result) {
      setDigest(result.digest);
      void loadImages(runtime);
    }
  };

  const pullLatest = async (image: ContainerImage) => {
    setMenu(null);
    if (await feedback.run(`Pulling ${image.reference}…`, () => containers.pull(runtime, image.reference), `Pulled ${image.reference}`)) {
      void loadImages(runtime);
    }
  };

  const remove = async (image: ContainerImage) => {
    setMenu(null);
    const ok = await feedback.confirm({
      title: `Remove ${image.reference}?`,
      message: `The image is deleted from ${current?.name ?? runtime}. You can pull it again later.`,
      confirm: "Remove", destructive: true,
    });
    if (!ok) return;
    if (await feedback.run(`Removing ${image.reference}…`, () => containers.removeImage(runtime, image.reference), "Image removed")) {
      void loadImages(runtime);
    }
  };

  if (loadError) return <Alert severity="error" action={<Button color="inherit" onClick={load}>Retry</Button>}>{loadError}</Alert>;
  if (!draft) return <CircularProgress aria-label="Loading container settings" />;

  const valid = !!draft.image.trim() && Number.isInteger(draft.capacity) && draft.capacity >= 1 && draft.capacity <= 16;
  return (
    <Stack spacing={3}>
      <Box>
        <Stack direction="row" sx={{ alignItems: "center", justifyContent: "space-between" }}>
          <Typography variant="overline" color="text.secondary">Runtime</Typography>
          <Tooltip title="Refresh runtime status"><IconButton size="small" aria-label="Refresh runtime status" onClick={load}><RefreshRounded fontSize="small" /></IconButton></Tooltip>
        </Stack>
        <TextField select fullWidth label="Container runtime" value={runtime} onChange={(e) => changeRuntime(e.target.value)} sx={{ mt: 1 }}>
          {(runtimes.length ? runtimes : [{ runtime: "docker", name: "Docker", supported: true } as RuntimeInfo]).map((r) => (
            <MenuItem key={r.runtime} value={r.runtime} disabled={!r.supported}>{r.name}</MenuItem>
          ))}
        </TextField>
        {current && (
          <Stack direction="row" useFlexGap sx={{ mt: 1.5, gap: 1, flexWrap: "wrap", alignItems: "center" }}>
            <Chip size="small" variant="outlined" color={current.running ? "success" : "warning"} label={statusText(current)} />
            {current.version && <Chip size="small" variant="outlined" label={`Version ${current.version}`} />}
            {current.installable && <Button size="small" variant="contained" onClick={install}>Install</Button>}
            {current.runtime === "container" && current.installed && !current.running && <Button size="small" onClick={start}>Start service</Button>}
          </Stack>
        )}
        {current?.detail && <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 1 }}>{current.detail}</Typography>}
      </Box>

      <Box>
        <Typography variant="overline" color="text.secondary">Execution</Typography>
        <Stack spacing={2} sx={{ mt: 1 }}>
          <FormControlLabel control={<Switch checked={draft.enabled} disabled={!allowEnable && !draft.enabled} onChange={(e) => edit("enabled", e.target.checked)} />}
            label="Run student code in grading containers" />
          <Autocomplete freeSolo options={(images ?? []).map((i) => i.reference)} value={draft.image}
            onInputChange={(_, value) => edit("image", value)}
            renderInput={(params) => <TextField {...params} label="Grading image" helperText="Choose a local image or enter a registry reference." />} />
          <TextField type="number" label="Maximum live containers" value={draft.capacity || ""} onChange={(e) => edit("capacity", Number(e.target.value))}
            slotProps={{ htmlInput: { min: 1, max: 16, step: 1 } }} />
          {digest && <Typography sx={{ ...mono, color: "text.secondary" }}>{digest}</Typography>}
          <Stack direction="row" spacing={1} sx={{ justifyContent: "flex-end" }}>
            <Button onClick={test} disabled={!draft.image.trim()}>Test image</Button>
            <Button variant="contained" onClick={save} disabled={!valid}>Save</Button>
          </Stack>
        </Stack>
      </Box>

      <Box>
        <Stack direction="row" sx={{ alignItems: "center", justifyContent: "space-between" }}>
          <Typography variant="overline" color="text.secondary">Images</Typography>
          <Button size="small" startIcon={<DownloadRounded />} disabled={!current?.running} onClick={() => setPullOpen(true)}>Pull image</Button>
        </Stack>
        {imagesError && <Alert severity="warning" sx={{ mt: 1 }}>{imagesError}</Alert>}
        {images === null ? <CircularProgress size={22} sx={{ mt: 1 }} aria-label="Loading images" /> :
          !images.length && !imagesError ? <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>No local images.</Typography> :
            <List dense disablePadding>
              {images.map((image) => {
                const inUse = saved?.runtime === runtime && saved?.image === image.reference;
                return (
                  <ListItem key={image.reference} disableGutters secondaryAction={
                    <IconButton edge="end" aria-label={`Actions for ${image.reference}`} onClick={(e) => setMenu({ anchor: e.currentTarget, image })}><MoreVertRounded /></IconButton>
                  }>
                    <ListItemIcon sx={{ minWidth: 36 }}><Inventory2Outlined fontSize="small" /></ListItemIcon>
                    <ListItemText sx={{ mr: 6 }}
                      primary={<Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                        <Box component="span" sx={{ overflowWrap: "anywhere" }}>{image.reference}</Box>
                        {inUse && <Chip size="small" color="primary" variant="outlined" label="In use" />}
                      </Stack>}
                      secondary={[image.size, formatDate(image.created)].filter(Boolean).join(" · ")} />
                  </ListItem>
                );
              })}
            </List>}
        <Menu anchorEl={menu?.anchor} open={!!menu} onClose={() => setMenu(null)}>
          <MenuItem onClick={() => { if (menu) edit("image", menu.image.reference); setMenu(null); }}>Use for grading</MenuItem>
          <MenuItem disabled={menu?.image.reference.startsWith("sha256:")} onClick={() => menu && void pullLatest(menu.image)}>Pull latest</MenuItem>
          <MenuItem sx={{ color: "error.main" }} onClick={() => menu && void remove(menu.image)}>Remove…</MenuItem>
        </Menu>
      </Box>

      <PullImageDialog open={pullOpen} runtime={current?.name ?? runtime} onClose={() => setPullOpen(false)}
        onPull={async (reference) => {
          await containers.pull(runtime, reference);
          feedback.toast(`Pulled ${reference}`, "success");
          void loadImages(runtime);
        }} />
    </Stack>
  );
}

function PullImageDialog({ open, runtime, onClose, onPull }: {
  open: boolean; runtime: string; onClose: () => void; onPull: (reference: string) => Promise<void>;
}) {
  const [reference, setReference] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => { if (open) { setReference(""); setError(""); } }, [open]);
  const submit = async () => {
    const value = reference.trim();
    if (!value || busy) return;
    setBusy(true); setError("");
    try {
      await onPull(value);
      onClose();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} onClose={busy ? undefined : onClose} fullWidth maxWidth="xs">
      <DialogTitle>Pull image</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {error && <Alert severity="error">{error}</Alert>}
          <TextField autoFocus label="Image" placeholder="ghcr.io/owner/image:tag" value={reference} disabled={busy}
            onChange={(e) => setReference(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") void submit(); }}
            helperText={`Downloads the image from its registry into ${runtime}.`} />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={busy}>Cancel</Button>
        <Button variant="contained" onClick={submit} disabled={!reference.trim() || busy}
          startIcon={busy ? <CircularProgress size={16} color="inherit" /> : undefined}>{busy ? "Pulling…" : "Pull"}</Button>
      </DialogActions>
    </Dialog>
  );
}
