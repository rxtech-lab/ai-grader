import { useEffect, useState } from "react";
import {
  Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Divider, FormControlLabel,
  IconButton, InputAdornment, MenuItem, Slider, Stack, Switch, TextField, Tooltip, Typography,
} from "@mui/material";
import ContentCopyRounded from "@mui/icons-material/ContentCopyRounded";
import { api, errorText } from "../api/client";
import type { Model } from "../api/types";
import { useFeedback } from "./Feedback";
import { useSettingsContext } from "./SettingsContext";

export function SettingsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { settings, setSettings } = useSettingsContext();
  const feedback = useFeedback();
  const [models, setModels] = useState<Model[] | null>(null);
  const [modelError, setModelError] = useState("");
  const [model, setModel] = useState("");
  const [concurrency, setConcurrency] = useState(3);
  const [port, setPort] = useState("8765");

  useEffect(() => {
    if (!open || !settings) return;
    setModel(settings.model);
    setConcurrency(settings.concurrency);
    setPort(String(settings.mcp?.port ?? 8765));
    if (models === null) {
      api.models().then(setModels).catch((err) => {
        setModels([]);
        setModelError(errorText(err));
      });
    }
  }, [open, settings, models]);

  if (!settings) return null;
  const save = async () => {
    const next = await feedback.run("Saving settings…", () => api.saveSettings(model, concurrency), "Settings saved");
    if (next) {
      setSettings(next);
      onClose();
    }
  };
  const toggleMCP = async (enabled: boolean) => {
    const next = await feedback.run(enabled ? "Starting MCP server…" : "Stopping MCP server…",
      () => api.saveMCP(enabled, Number(port)), enabled ? "MCP server enabled" : "MCP server disabled");
    if (next) setSettings(next);
  };
  const savePort = async () => {
    const next = await feedback.run("Saving MCP port…", () => api.saveMCP(!!settings.mcp?.enabled, Number(port)), "MCP port saved");
    if (next) setSettings(next);
  };

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Settings</DialogTitle>
      <DialogContent>
        <Stack spacing={3} sx={{ pt: 1 }}>
          <Box>
            <Typography variant="overline" color="text.secondary">Grading agent</Typography>
            <TextField select label="Model" value={model} onChange={(e) => setModel(e.target.value)} sx={{ mt: 1 }}
              helperText={modelError || "Used for grading and as the default Codex model in chat."}
              error={!!modelError}
              slotProps={{ input: { endAdornment: models === null ? <InputAdornment position="end"><CircularProgress size={18} /></InputAdornment> : undefined } }}>
              <MenuItem value="">Codex default</MenuItem>
              {models?.map((m) => <MenuItem key={m.id} value={m.id}>{m.name || m.id}<Typography component="span" variant="caption" color="text.secondary" sx={{ ml: 1 }}>{m.id}</Typography></MenuItem>)}
              {model && !models?.some((m) => m.id === model) && <MenuItem value={model}>{model}</MenuItem>}
            </TextField>
          </Box>
          <Box>
            <Typography gutterBottom>Parallel submissions: <b>{concurrency}</b></Typography>
            <Slider value={concurrency} min={1} max={16} step={1} marks onChange={(_, v) => setConcurrency(v as number)} valueLabelDisplay="auto" />
            <Typography variant="caption" color="text.secondary">How many hand-ins are graded at the same time. Each runs its own Codex agent.</Typography>
          </Box>
          {settings.runCode && <Alert severity="info">Code checks run in local Docker containers (--run-code).</Alert>}
          <Divider />
          <Box>
            <Typography variant="overline" color="text.secondary">Gradebook MCP</Typography>
            <Stack direction="row" spacing={2} sx={{ alignItems: "center", mt: 1 }}>
              <FormControlLabel control={<Switch checked={!!settings.mcp?.enabled} onChange={(e) => toggleMCP(e.target.checked)} />}
                label={settings.mcp?.url ? "Running" : settings.mcp?.enabled ? "Stopped" : "Disabled"} />
              <TextField size="small" label="Port" value={port} onChange={(e) => setPort(e.target.value.replace(/\D/g, ""))} sx={{ width: 140 }} />
              <Button onClick={savePort} disabled={String(settings.mcp?.port) === port}>Save port</Button>
            </Stack>
            {settings.mcp?.url && (
              <TextField size="small" value={settings.mcp.url} sx={{ mt: 2 }} slotProps={{ input: { readOnly: true, endAdornment: (
                <Tooltip title="Copy URL"><IconButton onClick={() => navigator.clipboard.writeText(settings.mcp!.url).then(() => feedback.toast("MCP URL copied"))}><ContentCopyRounded fontSize="small" /></IconButton></Tooltip>
              ) } }} />
            )}
            {settings.mcp?.error && <Alert severity="error" sx={{ mt: 2 }}>{settings.mcp.error}</Alert>}
            <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 1 }}>
              Local MCP clients can connect with Streamable HTTP while Grader runs.
            </Typography>
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Close</Button>
        <Button variant="contained" onClick={save}>Save</Button>
      </DialogActions>
    </Dialog>
  );
}
