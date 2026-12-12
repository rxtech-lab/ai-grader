import { useState } from "react";
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField } from "@mui/material";
import { api } from "../api/client";
import type { Homework, SubmissionGroup } from "../api/types";
import { useFeedback } from "../components/Feedback";

export function RenameGroupDialog({ homework, group, generation, onClose }: {
  homework: Homework; group: SubmissionGroup; generation: number; onClose: () => void;
}) {
  const feedback = useFeedback();
  const [name, setName] = useState(group.name);
  const trimmed = name.trim();
  const save = async () => {
    const saved = await feedback.run("Renaming group…", async () => {
      await api.renameGroup(homework, generation, group.id, group.name, trimmed);
      return true;
    }, "Group renamed");
    if (saved) onClose();
  };
  return (
    <Dialog open onClose={onClose} maxWidth="xs" fullWidth>
      <form onSubmit={(event) => { event.preventDefault(); void save(); }}>
        <DialogTitle>Rename group</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth sx={{ mt: 1 }} label="Group name" helperText={group.file} value={name}
            onChange={(event) => setName(event.target.value)} onFocus={(event) => event.target.select()} />
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2.5 }}>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="contained" disabled={!trimmed || trimmed === group.name}>Save</Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}
