import { useEffect, useState, type ReactNode } from "react";
import {
  Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Divider, FormControlLabel,
  IconButton, List, ListItemButton, ListItemIcon, ListItemText, Stack, Switch,
  TextField, Tooltip, Typography, useMediaQuery,
} from "@mui/material";
import ContentCopyRounded from "@mui/icons-material/ContentCopyRounded";
import SettingsOutlined from "@mui/icons-material/SettingsOutlined";
import AutoAwesomeOutlined from "@mui/icons-material/AutoAwesomeOutlined";
import Inventory2Outlined from "@mui/icons-material/Inventory2Outlined";
import GitHub from "@mui/icons-material/GitHub";
import { AgentSettingsPane } from "./AgentSettingsPane";
import { ContainerSettingsPane } from "./ContainerSettingsPane";
import { GitHubSettingsPane } from "./GitHubSettingsPane";
import { api } from "../api/client";
import { useFeedback } from "./Feedback";
import { useGradingNotificationSettings } from "./gradingNotifications";
import { useSettingsContext } from "./SettingsContext";

type Category = "general" | "agent" | "container" | "github";
const categories: { id: Category; label: string; icon: ReactNode }[] = [
  { id: "general", label: "General", icon: <SettingsOutlined fontSize="small" /> },
  { id: "agent", label: "Agent", icon: <AutoAwesomeOutlined fontSize="small" /> },
  { id: "container", label: "Container", icon: <Inventory2Outlined fontSize="small" /> },
  { id: "github", label: "GitHub", icon: <GitHub fontSize="small" /> },
];

export function SettingsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { settings, setSettings } = useSettingsContext();
  const narrow = useMediaQuery("(max-width:600px)");
  const [category, setCategory] = useState<Category>("general");
  const feedback = useFeedback();
  const notifications = useGradingNotificationSettings();
  const [port, setPort] = useState("8765");

  useEffect(() => {
    if (!open || !settings) return;
    setPort(String(settings.mcp?.port ?? 8765));
  }, [open, settings]);

  if (!settings) return null;
  const toggleMCP = async (enabled: boolean) => {
    const next = await feedback.run(enabled ? "Starting MCP server…" : "Stopping MCP server…",
      () => api.saveMCP(enabled, Number(port)), enabled ? "MCP server enabled" : "MCP server disabled");
    if (next) setSettings(next);
  };
  const savePort = async () => {
    const next = await feedback.run("Saving MCP port…", () => api.saveMCP(!!settings.mcp?.enabled, Number(port)), "MCP port saved");
    if (next) setSettings(next);
  };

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
      <Divider sx={{ my: 3 }} />
      <Typography variant="overline" color="text.secondary">Notifications</Typography>
      <Stack direction="row" spacing={2} sx={{ alignItems: "center", mt: 1, flexWrap: "wrap" }}>
        <FormControlLabel
          control={<Switch checked={notifications.enabled} onChange={(e) => notifications.setEnabled(e.target.checked)} />}
          label="Notify when grading completes"
        />
        {notifications.enabled && notifications.permission === "default" && (
          <Button size="small" variant="outlined" onClick={() => void notifications.requestPermission()}>
            Enable browser notifications
          </Button>
        )}
      </Stack>
      {notifications.enabled && notifications.permission === "denied" && (
        <Alert severity="info" sx={{ mt: 1.5 }}>
          Browser notifications are blocked for this site. Allow notifications in your browser settings to receive desktop alerts in the background.
        </Alert>
      )}
      <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 1 }}>
        Sends an in-app and browser notification when a grading or group identification batch finishes.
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
          overflowX: narrow ? "auto" : undefined,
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
          {category === "agent" && <AgentSettingsPane />}
          {category === "container" && <ContainerSettingsPane allowEnable />}
          {open && category === "github" && <GitHubSettingsPane />}
        </Box>
      </DialogContent>
      <DialogActions sx={{ px: 3, py: 1.5 }}>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}
