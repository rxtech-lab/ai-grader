import { useEffect, useState } from "react";
import {
  Alert, Autocomplete, Button, Chip, Dialog, DialogActions, DialogContent,
  DialogTitle, MenuItem, Stack, TextField, Typography,
} from "@mui/material";
import HelpOutlineRounded from "@mui/icons-material/HelpOutlineRounded";
import { api } from "../api/client";
import type { HomeworkSession, Job } from "../api/types";
import { useFeedback } from "../components/Feedback";

export function GroupQuestions({ session, jobs }: { session: HomeworkSession; jobs: Record<number, Job> }) {
  const feedback = useFeedback();
  const pending = (session.groups ?? []).filter(g => jobs[g.queue]?.issue);
  const [selected, setSelected] = useState("");
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [open, setOpen] = useState(false);
  const [sending, setSending] = useState(false);
  const hasQuestions = pending.length > 0;
  useEffect(() => { setOpen(hasQuestions); }, [hasQuestions]);
  const group = pending.find(g => g.id === selected) ?? pending[0];
  if (!group) return null;
  const job = jobs[group.queue];
  const key = group.id + "/" + job.finishedAt;
  const answer = answers[key] ?? "";
  const change = (text: string) => setAnswers(prev => ({ ...prev, [key]: text }));
  const submit = async () => {
    if (!job.issue || !answer.trim() || sending) return;
    const { classId, id } = session.homework;
    const issue = job.issue;
    setSending(true);
    const sent = await feedback.run("Sending answer…", () =>
      api.answerGroupQuestion(classId, id, session.generation, job.index, issue, answer.trim()), "Answer sent");
    setSending(false);
    if (sent && pending.length === 1) setOpen(false);
  };

  return <>
    <Chip icon={<HelpOutlineRounded />} color="warning" onClick={() => setOpen(true)}
      label={pending.length === 1 ? "1 question" : `${pending.length} questions`} />
    <Dialog open={open} fullWidth maxWidth="sm" onClose={() => !sending && setOpen(false)}>
      <DialogTitle>Grading questions</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2.5}>
          {pending.length > 1 && <TextField select label="Submission" value={group.id}
            onChange={e => setSelected(e.target.value)} disabled={sending}>
            {pending.map(g => <MenuItem key={g.id} value={g.id}>{g.name} · {g.file}</MenuItem>)}
          </TextField>}
          <div>
            <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{group.name}</Typography>
            <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: "anywhere" }}>{group.file}</Typography>
          </div>
          <Alert severity="warning" sx={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
            <Typography sx={{ fontWeight: 600 }}>{job.identifyOnly ? "Identify group members" : "Review group grading"}</Typography>
            {job.issue}
          </Alert>
          {!!session.groupRoster?.length && <Autocomplete options={session.groupRoster} value={null} blurOnSelect
            getOptionLabel={s => [s.name, s.studentId].filter(Boolean).join(" · ")}
            onChange={(_, s) => { if (s) change([answer, [s.name, s.studentId].filter(Boolean).join(" · ")].filter(Boolean).join("\n")); }}
            renderInput={params => <TextField {...params} label="Add a student from the class roster" />} />}
          <TextField multiline minRows={4} maxRows={9} label="Your answer" value={answer}
            placeholder="Confirm the members or explain how to assess their contributions."
            onChange={e => change(e.target.value)} helperText="The agent will retry this submission with your answer." />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button disabled={sending} onClick={() => setOpen(false)}>Later</Button>
        <Button variant="contained" disabled={sending || !answer.trim()} onClick={submit}>Send and retry</Button>
      </DialogActions>
    </Dialog>
  </>;
}
