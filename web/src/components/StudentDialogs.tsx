import { useEffect, useState } from "react";
import {
  Accordion, AccordionDetails, AccordionSummary, Box, Button, Chip, CircularProgress, Dialog, DialogActions,
  DialogContent, DialogTitle, Stack, TextField, Typography,
} from "@mui/material";
import ExpandMoreRounded from "@mui/icons-material/ExpandMoreRounded";
import { api, errorText } from "../api/client";
import type { GradeRecord, Homework, Student } from "../api/types";
import { useFeedback } from "./Feedback";
import { fmt, ScoreBar } from "./common";

export function EditStudentDialog({ student, classId, onClose, onSaved }: { classId?: number; student: Student | null; onClose: () => void; onSaved: () => void }) {
  const feedback = useFeedback();
  const [draft, setDraft] = useState<Student | null>(null);
  useEffect(() => setDraft(student), [student]);
  if (!draft || !student) return <Dialog open={false} />;
  const set = (patch: Partial<Student>) => setDraft({ ...draft, ...patch });
  const save = async () => {
    const saved = await feedback.run("Saving student…", () => api.updateStudent(student, draft, classId), (s) => `Saved ${s.name}`);
    if (saved) onSaved();
  };
  return (
    <Dialog open onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>Edit student</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {classId !== undefined && (
            <Typography color="text.secondary" variant="body2">
              Student ID {student.displayId} · Changes apply only to this class.
            </Typography>
          )}
          <TextField label="Display name" value={draft.name} onChange={(e) => set({ name: e.target.value })} autoFocus />
          <TextField label="First name" value={draft.firstName ?? ""} onChange={(e) => set({ firstName: e.target.value })} />
          <TextField label="Last name" value={draft.lastName ?? ""} onChange={(e) => set({ lastName: e.target.value })} />
          <TextField label="Email" value={draft.email ?? ""} onChange={(e) => set({ email: e.target.value })} />
          {classId === undefined && <TextField label="Student ID" value={draft.studentId} onChange={(e) => set({ studentId: e.target.value })}
            helperText="The previous ID keeps matching earlier submissions." />}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={save} disabled={!draft.studentId.trim() || !draft.name.trim()}>Save</Button>
      </DialogActions>
    </Dialog>
  );
}

/** Confirms with the affected classes and grades, then moves the student to the Recycle Bin. */
export function useDeleteStudent(classId?: number) {
  const feedback = useFeedback();
  return async (student: Student) => {
    if (!student.displayId) {
      feedback.toast("This legacy roster entry needs an official student ID in its roster CSV.", "error");
      return false;
    }
    if (classId !== undefined) {
      const path = `/api/classes/${classId}/students/${encodeURIComponent(student.studentId)}/delete`;
      const confirmed = await feedback.confirm({
        title: `Remove ${student.name} from this class?`,
        message: "This hides the student’s roster entry, submissions and grades in this class. Other classes are unaffected. Restore the enrollment from the Recycle Bin.",
        confirm: "Remove from class", destructive: true,
      });
      if (!confirmed) return false;
      return !!(await feedback.run("Removing student…", async () => {
        const { confirmation } = await api.beginDelete(path);
        await api.removeClassStudent(classId, student, confirmation);
        return true;
      }, "Student removed from class"));
    }
    const impact = await feedback.run("Checking affected classes and grades…", () => api.studentImpact(student.studentId));
    if (!impact) return false;
    const confirmation = await feedback.confirmDelete(`/api/students/${encodeURIComponent(student.studentId)}/delete`, student.name,
      `The student will be hidden from the directory, rosters, and grades.\n\nAffected classes: ${impact.classes}\nGraded homework records: ${impact.grades}`);
    if (!confirmation) return false;
    const done = await feedback.run("Deleting student…", () => api.deleteStudent(student.studentId, impact, confirmation).then(() => true), "Student moved to Recycle Bin");
    return !!done;
  };
}

export function StudentHistoryDialog({ student, onClose }: { student: Student | null; onClose: () => void }) {
  const [entries, setEntries] = useState<{ homework: Homework; record: GradeRecord }[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!student) return;
    setEntries(null);
    setError("");
    api.studentHistory(student.studentId).then(setEntries).catch((err) => setError(errorText(err)));
  }, [student]);
  if (!student) return <Dialog open={false} />;
  return (
    <Dialog open onClose={onClose} maxWidth="md" fullWidth slotProps={{ paper: { sx: { height: "min(820px, 90vh)" } } }}>
      <DialogTitle>
        {student.name}
        <Typography color="text.secondary">{[student.displayId, student.email].filter(Boolean).join(" · ")}</Typography>
      </DialogTitle>
      <DialogContent>
        {error && <Typography color="error">{error}</Typography>}
        {!entries && !error && <Box sx={{ display: "grid", placeItems: "center", py: 8 }}><CircularProgress /></Box>}
        {entries?.length === 0 && <Typography color="text.secondary" sx={{ py: 6, textAlign: "center" }}>No grade records for this student.</Typography>}
        {entries?.map(({ homework, record }, i) => (
          <Accordion key={i} disableGutters elevation={0} sx={{ border: 1, borderColor: "divider", borderRadius: "14px !important", mb: 1, "&:before": { display: "none" } }}>
            <AccordionSummary expandIcon={<ExpandMoreRounded />}>
              <Box sx={{ flex: 1, minWidth: 0, pr: 2 }}>
                <Typography sx={{ fontWeight: 600 }}>{homework.name}</Typography>
                <Typography variant="body2" color="text.secondary">
                  {homework.courseNumber ? `${homework.year} ${homework.term} ${homework.courseNumber}` : "Legacy"}
                </Typography>
              </Box>
              <Stack sx={{ alignItems: "flex-end", minWidth: 140 }}>
                <Typography sx={{ fontWeight: 700 }}>{record.grades.length ? `${fmt(record.final)} / ${fmt(homework.totalPoints)}` : "Ungraded"}</Typography>
                {record.grades.length > 0 && !record.complete && <Chip size="small" color="warning" label="partial" />}
              </Stack>
            </AccordionSummary>
            <AccordionDetails>
              <Stack spacing={1.5}>
                {homework.questions.map((q, qi) => {
                  const g = record.grades.find((x) => x.index === qi);
                  return (
                    <Box key={qi}>
                      <Stack sx={{ justifyContent: "space-between" }} direction="row">
                        <Typography sx={{ fontWeight: 600 }} variant="body2">Q{qi + 1} · {q.title}</Typography>
                        <Typography variant="body2">{g ? `${fmt(g.score)} / ${fmt(q.totalPoints)}` : "—"}</Typography>
                      </Stack>
                      {g && <ScoreBar score={g.score} total={q.totalPoints} />}
                      {g?.feedback && <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: "pre-wrap", mt: 0.5 }}>{g.feedback}</Typography>}
                    </Box>
                  );
                })}
                {record.feedback && <Typography variant="body2" sx={{ fontStyle: "italic" }}>{record.feedback}</Typography>}
              </Stack>
            </AccordionDetails>
          </Accordion>
        ))}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}><Button onClick={onClose}>Close</Button></DialogActions>
    </Dialog>
  );
}
