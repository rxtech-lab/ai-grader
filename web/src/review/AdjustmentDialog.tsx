import { useState } from "react";
import {
  Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, List,
  ListItemButton, ListItemText, Stack, TextField, ToggleButton, ToggleButtonGroup, Typography,
} from "@mui/material";
import { api } from "../api/client";
import type { HomeworkSession, Row } from "../api/types";
import { fmt } from "../components/common";
import { useFeedback } from "../components/Feedback";
import { scoreOf } from "./useHomeworkSession";

export const signedPoints = (value: number) => (value > 0 ? "+" : "") + fmt(value);
const studentID = (row: Row) => row.rosterStudent?.displayId || row.displayId;

export function AdjustmentDialog({ session, current, onClose }: {
  session: HomeworkSession; current: Row; onClose: () => void;
}) {
  const feedback = useFeedback();
  const record = session.records[current.record];
  const [kind, setKind] = useState(record.adjustment > 0 ? "Bonus" : "Deduct");
  const [amount, setAmount] = useState(record.adjustment ? String(Math.abs(record.adjustment)) : "");
  const [reason, setReason] = useState(record.adjustmentReason ?? "");
  const [selected, setSelected] = useState(new Set([current.id]));
  const [search, setSearch] = useState("");
  const query = search.trim().toLowerCase();
  const rows = session.rows.filter(row => row.kind !== "group" && session.records[row.record]
    && [row.name, studentID(row)].some(text => text.toLowerCase().includes(query)));
  const clear = kind === "Clear";
  const valid = clear || (/^\d+(?:\.\d{1,2})?$/.test(amount) && Number(amount) > 0 && Number(amount) <= 1e12);
  const points = clear ? 0 : Number(amount) * (kind === "Bonus" ? 1 : -1);

  function toggle(id: string) {
    const next = new Set(selected);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setSelected(next);
  }

  async function save() {
    const saved = await feedback.run("Updating points…", async () => {
      await api.setAdjustments(session.homework, [...selected], points, clear ? "" : reason);
      return true;
    }, clear ? "Adjustments cleared" : "Points updated");
    if (saved) onClose();
  }

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Adjust points</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          <Typography variant="subtitle1">{session.homework.name}</Typography>
          <Stack direction="row" spacing={2}>
            <ToggleButtonGroup exclusive fullWidth size="small" color="primary" value={kind}
              onChange={(_, value) => { if (value) setKind(value); }}>
              {["Deduct", "Bonus", "Clear"].map(option => <ToggleButton key={option} value={option}>{option}</ToggleButton>)}
            </ToggleButtonGroup>
            {!clear && <TextField autoFocus size="small" label="Points" value={amount} sx={{ width: 145 }}
              error={!!amount && !valid} onChange={event => setAmount(event.target.value)} />}
          </Stack>
          {!clear && <TextField size="small" label="Reason (optional)" value={reason} onChange={event => setReason(event.target.value)} />}
          <Typography variant="body2" color="text.secondary">
            Replaces each selected student’s adjustment after scaling to the homework total. Scores can exceed full marks and stop at zero.
          </Typography>
          <Box>
            <Stack direction="row" sx={{ alignItems: "center", mb: 1 }}>
              <Typography variant="subtitle2" sx={{ flex: 1 }}>{selected.size} selected</Typography>
              <Button size="small" onClick={() => setSelected(new Set([...selected, ...rows.map(row => row.id)]))}>
                {query ? "Select matches" : "Select all"}
              </Button>
              <Button size="small" onClick={() => setSelected(new Set())}>Deselect all</Button>
            </Stack>
            <TextField fullWidth size="small" label="Search by name or student ID" value={search} onChange={event => setSearch(event.target.value)} />
            <List dense sx={{ maxHeight: 260, overflowY: "auto" }}>
              {rows.map(row => {
                const saved = session.records[row.record];
                const checked = selected.has(row.id);
                return (
                  <ListItemButton key={row.id} selected={checked} onClick={() => toggle(row.id)} sx={{ borderRadius: 2, pl: 0 }}>
                    <Checkbox checked={checked} tabIndex={-1} disableRipple slotProps={{ input: { "aria-label": row.name } }} />
                    <ListItemText primary={row.name} secondary={studentID(row)} />
                    {!!saved.adjustment && <Typography variant="caption" color="text.secondary" sx={{ mr: 2 }}>{signedPoints(saved.adjustment)}</Typography>}
                    <Typography variant="body2" sx={{ fontVariantNumeric: "tabular-nums" }}>
                      {fmt(saved.final)}
                      {checked && valid && <Box component="strong" sx={{ color: "primary.main" }}> → {fmt(scoreOf(session, saved.grades, points).final)}</Box>}
                    </Typography>
                  </ListItemButton>
                );
              })}
              {!rows.length && <Typography align="center" color="text.secondary">No matching students</Typography>}
            </List>
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!valid || !selected.size || !!session.running || !!session.queued} onClick={save}>
          {clear ? "Clear adjustments" : "Apply"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
