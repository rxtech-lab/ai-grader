import { useEffect, useState, type ReactNode } from "react";
import {
  Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel,
  IconButton, InputAdornment, List, ListItemButton, ListItemIcon, ListItemText, MenuItem, Slider, Stack, Switch,
  TextField, Tooltip, Typography, useMediaQuery,
} from "@mui/material";
import ContentCopyRounded from "@mui/icons-material/ContentCopyRounded";
import SettingsOutlined from "@mui/icons-material/SettingsOutlined";
import AutoAwesomeOutlined from "@mui/icons-material/AutoAwesomeOutlined";
import Inventory2Outlined from "@mui/icons-material/Inventory2Outlined";
import { ContainerSettingsPane } from "./ContainerSettingsPane";
import { api, errorText } from "../api/client";
import type { Model } from "../api/types";
import { useFeedback } from "./Feedback";
import { useSettingsContext } from "./SettingsContext";

type Category = "general" | "agent" | "container";
const categories: { id: Category; label: string; icon: ReactNode }[] = [
  { id: "general", label: "General", icon: <SettingsOutlined fontSize="small" /> },
  { id: "agent", label: "Agent", icon: <AutoAwesomeOutlined fontSize="small" /> },
  { id: "container", label: "Container", icon: <Inventory2Outlined fontSize="small" /> },
];

export function SettingsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { settings, setSettings } = useSettingsContext();
  const narrow = useMediaQuery("(max-width:600px)");
  const [category, setCategory] = useState<Category>("general");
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
    if (next) setSettings(next);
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

  const agentPane = (
    <Stack spacing={3}>
      <Box>
        <Typography variant="overline" color="text.secondary">Grading agent</Typography>
        <TextField select fullWidth label="Model" value={model} onChange={(e) => setModel(e.target.value)} sx={{ mt: 1 }}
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
      <Stack direction="row" sx={{ justifyContent: "flex-end" }}>
        <Button variant="contained" onClick={save}>Save</Button>
      </Stack>
    </Stack>
  );

  const generalPane = (
    <Box>
      <Typography variant="overline" color="text.secondary">Gradebook MCP</Typography>
      <Stack direction="row" spacing={2} sx={{ alignItems: "center", mt: 1 }}>
        <FormControlLabel control={<Switch checked={!!settings.mcp?.enabled} onChange={(e) => toggleMCP(e.target.checked)} />}
          label={settings.mcp?.url ? "Running" : settings.mcp?.enabled ? "Stopped" : "Disabled"} />
        <TextField size="small" label="Port" value={port} onChange={(e) => setPort(e.target.value.replace(/\D/g, ""))} sx={{ width: 140 }} />
        <Button onClick={savePort} disabled={String(settings.mcp?.port) === port}>Save port</Button>
      </Stack>
      {settings.mcp?.url && (
        <TextField size="small" fullWidth value={settings.mcp.url} sx={{ mt: 2 }} slotProps={{ input: { readOnly: true, endAdornment: (
          <Tooltip title="Copy URL"><IconButton onClick={() => navigator.clipboard.writeText(settings.mcp!.url).then(() => feedback.toast("MCP URL copied"))}><ContentCopyRounded fontSize="small" /></IconButton></Tooltip>
        ) } }} />
      )}
      {settings.mcp?.error && <Alert severity="error" sx={{ mt: 2 }}>{settings.mcp.error}</Alert>}
      <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 1 }}>
        Local MCP clients can connect with Streamable HTTP while Grader runs.
      </Typography>
    </Box>
  );

  return (
    <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth fullScreen={narrow}
      slotProps={{ paper: { sx: { height: narrow ? "100%" : "min(82vh, 720px)" } } }}>
      <DialogTitle>Settings</DialogTitle>
      <DialogContent dividers sx={{ p: 0, display: "flex", flexDirection: narrow ? "column" : "row", minHeight: 0 }}>
        <List component="nav" aria-label="Settings categories" sx={{
          width: narrow ? "auto" : 200, flexShrink: 0, p: 1, display: narrow ? "flex" : "block",
          borderRight: narrow ? 0 : 1, borderBottom: narrow ? 1 : 0, borderColor: "divider",
        }}>
          {categories.map((c) => (
            <ListItemButton key={c.id} selected={category === c.id} onClick={() => setCategory(c.id)} sx={{ borderRadius: 2, mb: narrow ? 0 : 0.5 }}>
              <ListItemIcon sx={{ minWidth: 32 }}>{c.icon}</ListItemIcon>
              <ListItemText primary={c.label} />
            </ListItemButton>
          ))}
        </List>
        <Box sx={{ flex: 1, minWidth: 0, overflow: "auto", p: 3 }}>
          {category === "general" && generalPane}
          {category === "agent" && agentPane}
          {category === "container" && <ContainerSettingsPane allowEnable />}
        </Box>
      </DialogContent>
      <DialogActions sx={{ px: 3, py: 1.5 }}>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}
