import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  Box, Breadcrumbs, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, InputAdornment,
  LinearProgress, Link, List, ListItemButton, ListItemIcon, ListItemText, Stack, TextField, Tooltip, Typography,
} from "@mui/material";
import FolderRounded from "@mui/icons-material/FolderRounded";
import DescriptionOutlined from "@mui/icons-material/DescriptionOutlined";
import PictureAsPdfOutlined from "@mui/icons-material/PictureAsPdfOutlined";
import FolderZipOutlined from "@mui/icons-material/FolderZipOutlined";
import TableChartOutlined from "@mui/icons-material/TableChartOutlined";
import ArrowUpwardRounded from "@mui/icons-material/ArrowUpwardRounded";
import HomeRounded from "@mui/icons-material/HomeRounded";
import WorkspacesRounded from "@mui/icons-material/WorkspacesRounded";
import VisibilityRounded from "@mui/icons-material/VisibilityRounded";
import VisibilityOffRounded from "@mui/icons-material/VisibilityOffRounded";
import { motion } from "motion/react";
import { api, errorText } from "../api/client";
import type { DirEntry, DirListing } from "../api/types";
import { useSettings } from "./SettingsContext";

export type PickMode = "file" | "folder" | "any" | "save";

export interface PickOptions {
  title: string;
  mode: PickMode;
  /** Lowercase extensions such as ".csv". Others are hidden in file mode. */
  extensions?: string[];
  initialPath?: string;
  defaultName?: string;
  action?: string;
}

const Context = createContext<((o: PickOptions) => Promise<string | null>) | null>(null);

/** Returns a function that opens the server-backed local file picker. */
export function usePicker() {
  const pick = useContext(Context);
  if (!pick) throw new Error("PickerProvider missing");
  return pick;
}

const LAST_DIR = "grader.lastDir";

export function PickerProvider({ children }: { children: ReactNode }) {
  const [request, setRequest] = useState<(PickOptions & { resolve: (p: string | null) => void }) | null>(null);
  const pick = useCallback((options: PickOptions) => new Promise<string | null>((resolve) => setRequest({ ...options, resolve })), []);
  const finish = (path: string | null) => {
    request?.resolve(path);
    setRequest(null);
  };
  return (
    <Context.Provider value={pick}>
      {children}
      {request && <PickerDialog options={request} onClose={finish} />}
    </Context.Provider>
  );
}

function iconFor(entry: DirEntry) {
  if (entry.dir) return <FolderRounded color="primary" />;
  const name = entry.name.toLowerCase();
  if (name.endsWith(".pdf")) return <PictureAsPdfOutlined color="error" />;
  if (/\.(zip|tar|tgz|gz)$/.test(name)) return <FolderZipOutlined color="warning" />;
  if (/\.(csv|xlsx)$/.test(name)) return <TableChartOutlined color="success" />;
  return <DescriptionOutlined color="action" />;
}

const formatSize = (n: number) => (n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`);

function PickerDialog({ options, onClose }: { options: PickOptions; onClose: (p: string | null) => void }) {
  const settings = useSettings();
  const sep = settings?.separator ?? "/";
  const [listing, setListing] = useState<DirListing | null>(null);
  const [address, setAddress] = useState("");
  const [selected, setSelected] = useState<string>("");
  const [name, setName] = useState(options.defaultName ?? "");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [hidden, setHidden] = useState(false);

  const open = useCallback(async (path: string) => {
    setLoading(true);
    setError("");
    try {
      const data = await api.listDir(path, hidden);
      setListing(data);
      setAddress(data.path);
      setSelected(data.file || "");
      if (data.file && options.mode === "save") setName(data.file.split(sep).pop() ?? "");
      localStorage.setItem(LAST_DIR, data.path);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setLoading(false);
    }
  }, [hidden, options.mode, sep]);

  useEffect(() => {
    open(options.initialPath || localStorage.getItem(LAST_DIR) || "");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hidden]);

  const entries = useMemo(() => {
    const all = listing?.entries ?? [];
    if (options.mode === "folder") return all.filter((e) => e.dir);
    if (!options.extensions?.length) return all;
    return all.filter((e) => e.dir || options.extensions!.some((ext) => e.name.toLowerCase().endsWith(ext)));
  }, [listing, options]);

  const crumbs = useMemo(() => {
    if (!listing) return [];
    const parts = listing.path.split(sep).filter(Boolean);
    const root = listing.path.startsWith(sep) ? sep : "";
    return parts.map((part, i) => ({ label: part, path: root + parts.slice(0, i + 1).join(sep) + (i === 0 && !root ? sep : "") }));
  }, [listing, sep]);

  const choose = (entry: DirEntry) => {
    if (entry.dir) {
      if (options.mode === "folder" || options.mode === "any") setSelected(entry.path);
      return;
    }
    if (options.mode === "folder") return;
    setSelected(entry.path);
    if (options.mode === "save") setName(entry.name);
  };

  const activate = (entry: DirEntry) => {
    if (entry.dir) open(entry.path);
    else if (options.mode !== "folder" && options.mode !== "save") onClose(entry.path);
    else if (options.mode === "save") setName(entry.name);
  };

  const result = () => {
    if (!listing) return "";
    if (options.mode === "save") return name.trim() ? listing.path.replace(new RegExp(`\\${sep}$`), "") + sep + name.trim() : "";
    if (selected) return selected;
    return options.mode === "folder" || options.mode === "any" ? listing.path : "";
  };
  const target = result();

  return (
    <Dialog open onClose={() => onClose(null)} maxWidth="md" fullWidth slotProps={{ paper: { sx: { height: "min(760px, 90vh)" } } }}>
      <DialogTitle sx={{ pb: 1 }}>{options.title}</DialogTitle>
      <DialogContent sx={{ display: "flex", flexDirection: "column", gap: 1.5, pb: 0 }}>
        <Stack sx={{ alignItems: "center" }} direction="row" spacing={1}>
          <Tooltip title="Up one folder">
            <span>
              <IconButton disabled={!listing?.parent} onClick={() => listing?.parent && open(listing.parent)}>
                <ArrowUpwardRounded />
              </IconButton>
            </span>
          </Tooltip>
          <TextField size="small" value={address} onChange={(e) => setAddress(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && open(address)} placeholder="Type a path and press Enter"
            slotProps={{ input: { sx: { fontFamily: "ui-monospace, monospace", fontSize: 13 },
              endAdornment: <InputAdornment position="end"><Button size="small" onClick={() => open(address)}>Go</Button></InputAdornment> } }} />
          <Tooltip title={hidden ? "Hide hidden files" : "Show hidden files"}>
            <IconButton onClick={() => setHidden(!hidden)}>{hidden ? <VisibilityOffRounded /> : <VisibilityRounded />}</IconButton>
          </Tooltip>
        </Stack>
        <Stack direction="row" spacing={1} sx={{ alignItems: "center", minHeight: 32 }}>
          {settings && (
            <>
              <Chip icon={<WorkspacesRounded />} label="Workspace" size="small" onClick={() => open(settings.workspace)} variant="outlined" />
              <Chip icon={<HomeRounded />} label="Home" size="small" onClick={() => open(settings.home)} variant="outlined" />
            </>
          )}
          <Breadcrumbs maxItems={6} sx={{ ml: 1, fontSize: 13, overflow: "hidden" }}>
            {crumbs.map((c) => (
              <Link key={c.path} component="button" underline="hover" color="inherit" onClick={() => open(c.path)}>{c.label}</Link>
            ))}
          </Breadcrumbs>
        </Stack>
        <Box sx={{ flex: 1, minHeight: 0, border: 1, borderColor: "divider", borderRadius: 3, overflow: "auto", position: "relative" }}>
          {loading && <LinearProgress sx={{ position: "absolute", inset: "0 0 auto", borderRadius: 0, height: 3 }} />}
          {error && <Typography color="error" sx={{ p: 2 }}>{error}</Typography>}
          <List dense disablePadding sx={{ p: 0.5 }}>
            {entries.map((entry, i) => (
              <motion.div key={entry.path} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: Math.min(i, 20) * 0.012 }}>
                <ListItemButton selected={selected === entry.path} onClick={() => choose(entry)} onDoubleClick={() => activate(entry)}>
                  <ListItemIcon sx={{ minWidth: 40 }}>{iconFor(entry)}</ListItemIcon>
                  <ListItemText primary={entry.name} slotProps={{ primary: { noWrap: true } }} />
                  {!entry.dir && <Typography variant="caption" color="text.secondary">{formatSize(entry.size)}</Typography>}
                </ListItemButton>
              </motion.div>
            ))}
            {!loading && entries.length === 0 && !error && (
              <Typography color="text.secondary" sx={{ p: 3, textAlign: "center" }}>This folder is empty.</Typography>
            )}
          </List>
        </Box>
        {options.mode === "save" && (
          <TextField label="File name" size="small" value={name} onChange={(e) => setName(e.target.value)} autoFocus
            helperText={options.extensions?.length ? `Use ${options.extensions.join(" or ")}` : undefined} />
        )}
      </DialogContent>
      <DialogActions sx={{ px: 3, py: 2, gap: 1 }}>
        <Typography variant="caption" color="text.secondary" noWrap sx={{ flex: 1, fontFamily: "ui-monospace, monospace" }}>{target}</Typography>
        <Button onClick={() => onClose(null)}>Cancel</Button>
        <Button variant="contained" disabled={!target} onClick={() => onClose(target)}>
          {options.action ?? (options.mode === "save" ? "Save" : options.mode === "folder" ? "Choose folder" : "Open")}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
