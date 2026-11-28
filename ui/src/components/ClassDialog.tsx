import { useEffect, useState } from "react";
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, IconButton,
  Stack, TextField, Tooltip, Typography,
} from "@mui/material";
import UploadFileRounded from "@mui/icons-material/UploadFileRounded";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import CloseRounded from "@mui/icons-material/CloseRounded";
import { api, errorText, type ClassInput, type RosterPreview } from "../api/client";
import { TERMS, type ClassInfo } from "../api/types";
import { usePicker } from "./FilePicker";
import { useFeedback } from "./Feedback";

/** Create a class (optionally from a roster CSV) or edit an existing offering. */
export function ClassDialog({ open, existing, onClose, onSaved }: {
  open: boolean; existing?: ClassInfo | null; onClose: () => void; onSaved: (c: ClassInfo) => void;
}) {
  const pick = usePicker();
  const feedback = useFeedback();
  const [draft, setDraft] = useState<ClassInput>({ name: "", courseNumber: "", term: "Fall", year: new Date().getFullYear() });
  const [roster, setRoster] = useState<{ path: string; preview: RosterPreview } | null>(null);
  const [suggesting, setSuggesting] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setError("");
    setRoster(null);
    setDraft(existing
      ? { name: existing.name, courseNumber: existing.courseNumber, term: existing.term || "Fall", year: existing.year || new Date().getFullYear() }
      : { name: "", courseNumber: "", term: "Fall", year: new Date().getFullYear() });
  }, [open, existing]);

  const chooseRoster = async () => {
    const path = await pick({ title: "Choose roster CSV", mode: "file", extensions: [".csv"] });
    if (!path) return;
    try {
      const preview = await api.previewRoster(path);
      setRoster({ path, preview });
      setDraft((d) => ({
        name: d.name || preview.name,
        courseNumber: d.courseNumber || preview.courseNumber,
        term: preview.term || d.term,
        year: preview.year || d.year,
      }));
    } catch (err) {
      setError(errorText(err));
    }
  };

  const suggest = async () => {
    if (!roster) return;
    setSuggesting(true);
    try {
      const { name } = await api.suggestClassName(roster.path);
      setDraft((d) => ({ ...d, name }));
    } catch (err) {
      feedback.toast(errorText(err), "error");
    } finally {
      setSuggesting(false);
    }
  };

  const save = async () => {
    const input = { ...draft, rosterPath: roster?.path };
    const saved = await feedback.run(existing ? "Saving class…" : "Creating class…",
      () => (existing ? api.updateClass(existing.id, input) : api.createClass(input)), existing ? "Class updated" : "Class created");
    if (saved) onSaved(saved);
  };

  const set = (patch: Partial<ClassInput>) => setDraft((d) => ({ ...d, ...patch }));
  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{existing ? "Edit class" : "New class"}</DialogTitle>
      <DialogContent>
        <Stack spacing={2.5} sx={{ pt: 1 }}>
          {!existing && (
            <Box sx={{ p: 2, borderRadius: 4, border: 1, borderColor: "divider", borderStyle: "dashed" }}>
              {roster ? (
                <Stack sx={{ alignItems: "center" }} direction="row" spacing={1.5}>
                  <UploadFileRounded color="primary" />
                  <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Typography sx={{ fontWeight: 600 }} noWrap>{roster.path.split(/[\\/]/).pop()}</Typography>
                    <Typography variant="body2" color="text.secondary">{roster.preview.members.length} students will be enrolled</Typography>
                  </Box>
                  <IconButton onClick={() => setRoster(null)}><CloseRounded /></IconButton>
                </Stack>
              ) : (
                <Stack sx={{ alignItems: "center" }} direction="row" spacing={2}>
                  <Box sx={{ flex: 1 }}>
                    <Typography sx={{ fontWeight: 600 }}>Roster (optional)</Typography>
                    <Typography variant="body2" color="text.secondary">Import a CSV with Student ID, First Name, Last Name and Email, or start empty.</Typography>
                  </Box>
                  <Button variant="outlined" startIcon={<UploadFileRounded />} onClick={chooseRoster}>Import CSV</Button>
                </Stack>
              )}
            </Box>
          )}
          <TextField label="Class name" value={draft.name} onChange={(e) => set({ name: e.target.value })} autoFocus
            slotProps={{ input: { endAdornment: roster?.preview.canSuggest ? (
              <Tooltip title="Suggest a name with Codex">
                <IconButton onClick={suggest} disabled={suggesting}>{suggesting ? <CircularProgress size={18} /> : <AutoAwesomeRounded />}</IconButton>
              </Tooltip>
            ) : undefined } }} />
          <TextField label="Course number" placeholder="MSBD5017" value={draft.courseNumber} onChange={(e) => set({ courseNumber: e.target.value.toUpperCase() })} />
          <Stack direction="row" spacing={2}>
            <Box sx={{ flex: 1 }}>
              <Typography variant="caption" color="text.secondary">Term</Typography>
              <Stack direction="row" spacing={1} sx={{ mt: 0.5 }}>
                {TERMS.map((t) => <Chip key={t} label={t} color={draft.term === t ? "primary" : "default"} variant={draft.term === t ? "filled" : "outlined"} onClick={() => set({ term: t })} />)}
              </Stack>
            </Box>
            <TextField label="Year" type="number" value={draft.year} onChange={(e) => set({ year: Number(e.target.value) })} sx={{ width: 120 }} />
          </Stack>
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={save} disabled={!draft.name.trim() || !draft.courseNumber.trim() || String(draft.year).length !== 4}>
          {existing ? "Save" : "Create class"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
