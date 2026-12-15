import { useEffect, useMemo, useState, type ReactNode } from "react";
import {
  Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, InputAdornment, LinearProgress, Tab, Table,
  TableBody, TableCell, TableContainer, TableHead, TableRow, Tabs, TextField, Typography,
} from "@mui/material";
import SearchRounded from "@mui/icons-material/SearchRounded";
import { ApiError } from "../api/client";
import type { Report, ReportSheet } from "../api/types";
import type { PickOptions } from "./FilePicker";
import { useFeedback } from "./Feedback";

export const fmt = (n: number) => (Number.isInteger(n) ? String(n) : String(Math.round(n * 100) / 100));

export function scoreColor(score: number, total: number): "success" | "warning" | "error" {
  if (total <= 0 || score / total >= 0.85) return "success";
  return score / total >= 0.6 ? "warning" : "error";
}

export function ScoreBar({ score, total, progress }: { score: number; total: number; progress?: boolean }) {
  const pct = total > 0 ? Math.max(0, Math.min(100, (score / total) * 100)) : 100;
  return <LinearProgress variant="determinate" value={pct} color={progress ? "primary" : scoreColor(score, total)} />;
}

/** A single-field dialog for renames and names. */
export function PromptDialog({ open, title, label, initial = "", action = "Save", helper, onClose, onSubmit }: {
  open: boolean; title: string; label: string; initial?: string; action?: string; helper?: ReactNode;
  onClose: () => void; onSubmit: (value: string) => void;
}) {
  const [value, setValue] = useState(initial);
  useEffect(() => { if (open) setValue(initial); }, [open, initial]);
  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent>
        <TextField autoFocus label={label} value={value} onChange={(e) => setValue(e.target.value)} sx={{ mt: 1 }} helperText={helper}
          onKeyDown={(e) => e.key === "Enter" && value.trim() && onSubmit(value.trim())} />
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!value.trim()} onClick={() => onSubmit(value.trim())}>{action}</Button>
      </DialogActions>
    </Dialog>
  );
}

export function SearchField({ value, onChange, placeholder = "Search by name, ID, or email" }: { value: string; onChange: (v: string) => void; placeholder?: string }) {
  return (
    <TextField size="small" value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} sx={{ maxWidth: 360 }}
      slotProps={{ input: { startAdornment: <InputAdornment position="start"><SearchRounded fontSize="small" /></InputAdornment>, sx: { borderRadius: 99 } } }} />
  );
}

export const slug = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, "_").replace(/^_|_$/g, "");
export const today = () => new Date().toISOString().slice(0, 10);

/**
 * Asks for a destination with the local picker and writes an export,
 * confirming before replacing an existing file.
 */
export function useExportFlow(pick: (o: PickOptions) => Promise<string | null>) {
  const feedback = useFeedback();
  return async (defaultName: string, write: (path: string, overwrite: boolean) => Promise<{ path: string }>) => {
    const path = await pick({ title: "Export grades", mode: "save", extensions: [".csv", ".xlsx"], defaultName, action: "Export" });
    if (!path) return;
    let overwrite = false;
    for (;;) {
      let conflict = false;
      await feedback.run("Writing export…", async () => {
        try {
          return await write(path, overwrite);
        } catch (err) {
          if (err instanceof ApiError && err.status === 409 && !overwrite) {
            conflict = true;
            return null;
          }
          throw err;
        }
      }, (r) => (r ? `Exported to ${r.path}` : ""));
      if (!conflict) return;
      const ok = await feedback.confirm({ title: "Replace file?", message: `${path.split(/[\\/]/).pop()} already exists. Replace it?`, confirm: "Replace", destructive: true });
      if (!ok) return;
      overwrite = true;
    }
  };
}

/** Shows a report, with a tab per worksheet and each custom sheet laid out as exported. */
export function ReportTable({ report, maxHeight = 520 }: { report: Report; maxHeight?: number | null }) {
  const sheets = report.sheets ?? [];
  const [selected, setSelected] = useState(0);
  useEffect(() => setSelected(0), [report]);
  const sheet = sheets[selected] as ReportSheet | undefined;
  const table = sheet?.custom
    ? <SheetTable sheet={sheet} maxHeight={maxHeight} />
    : <EntryTable report={sheet ? { rosterOnly: sheet.rosterOnly, rows: sheet.rows } : report} maxHeight={maxHeight} />;
  if (sheets.length < 2) return table;
  return (
    <Box sx={{ display: "flex", flexDirection: "column", minHeight: 0 }}>
      <Tabs value={Math.min(selected, sheets.length - 1)} onChange={(_, v: number) => setSelected(v)} variant="scrollable"
        aria-label="Workbook sheets" sx={{ flexShrink: 0, mb: 1 }}>
        {sheets.map((s, i) => <Tab key={i} label={`${s.name} (${s.cells.length})`} />)}
      </Tabs>
      {table}
    </Box>
  );
}

/** Cells exactly as written to the file, for sheets with custom rows or columns. */
function SheetTable({ sheet, maxHeight }: { sheet: ReportSheet; maxHeight: number | null }) {
  const [query, setQuery] = useState("");
  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return sheet.cells.filter((cells) => !q || cells.some((c) => String(c).toLowerCase().includes(q)));
  }, [sheet, query]);
  return (
    <Box sx={{ display: "flex", flexDirection: "column", minHeight: 0 }}>
      <Box sx={{ flexShrink: 0, mb: 1.5 }}><SearchField value={query} onChange={setQuery} placeholder="Search this sheet" /></Box>
      <TableContainer role="region" aria-label={`${sheet.name} rows`} tabIndex={0}
        sx={{ overflow: "auto", maxHeight: maxHeight ?? undefined, border: 1, borderColor: "divider", borderRadius: 3 }}>
        <Table size="small" stickyHeader>
          <TableHead>
            <TableRow>{sheet.columns.map((c, i) => <TableCell key={i} sx={{ whiteSpace: "nowrap" }}>{c}</TableCell>)}</TableRow>
          </TableHead>
          <TableBody>
            {rows.map((cells, i) => (
              <TableRow key={i} hover>
                {sheet.columns.map((_, j) => {
                  const cell = cells[j] ?? "";
                  return (
                    <TableCell key={j} align={typeof cell === "number" ? "right" : "left"} sx={{ whiteSpace: "nowrap", fontVariantNumeric: "tabular-nums" }}>
                      {typeof cell === "number" ? fmt(cell) : cell}
                    </TableCell>
                  );
                })}
              </TableRow>
            ))}
            {rows.length === 0 && <TableRow><TableCell colSpan={Math.max(1, sheet.columns.length)} align="center" sx={{ py: 4, color: "text.secondary" }}>No rows.</TableCell></TableRow>}
          </TableBody>
        </Table>
      </TableContainer>
    </Box>
  );
}

function EntryTable({ report, maxHeight }: { report: Report; maxHeight: number | null }) {
  const [query, setQuery] = useState("");
  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return report.rows.filter((r) => !q || `${r.student.name} ${r.student.displayId} ${r.student.email ?? ""} ${r.homework?.title ?? ""}`.toLowerCase().includes(q));
  }, [report, query]);
  return (
    <Box sx={{ display: "flex", flexDirection: "column", minHeight: 0 }}>
      <Box sx={{ flexShrink: 0, mb: 1.5 }}><SearchField value={query} onChange={setQuery} /></Box>
      <TableContainer role="region" aria-label="Report rows" tabIndex={0}
        sx={{ overflowY: "auto", maxHeight: maxHeight ?? undefined, border: 1, borderColor: "divider", borderRadius: 3 }}>
        <Table size="small" stickyHeader>
          <TableHead>
            <TableRow>
              <TableCell>Student</TableCell>
              <TableCell>ID</TableCell>
              <TableCell>Class</TableCell>
              {report.rosterOnly ? <TableCell>Email</TableCell> : <><TableCell>Homework</TableCell><TableCell align="right">Score</TableCell></>}
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((r, i) => (
              <TableRow key={i} hover>
                <TableCell>{r.student.name}</TableCell>
                <TableCell sx={{ fontFamily: "ui-monospace, monospace" }}>{r.student.displayId}</TableCell>
                <TableCell>{r.class.label}</TableCell>
                {report.rosterOnly ? <TableCell>{r.student.email}</TableCell> : (
                  <>
                    <TableCell>{r.homework?.title}</TableCell>
                    <TableCell align="right">
                      {r.score == null ? <Typography variant="body2" color="text.secondary">Ungraded</Typography> : `${fmt(r.score)} / ${fmt(r.max)}`}
                      {r.score != null && !r.complete && <Chip size="small" label="partial" color="warning" sx={{ ml: 1 }} />}
                      {r.virtual && <Chip size="small" label="normalized" color="info" sx={{ ml: 1 }} />}
                    </TableCell>
                  </>
                )}
              </TableRow>
            ))}
            {rows.length === 0 && <TableRow><TableCell colSpan={5} align="center" sx={{ py: 4, color: "text.secondary" }}>No rows.</TableCell></TableRow>}
          </TableBody>
        </Table>
      </TableContainer>
    </Box>
  );
}
