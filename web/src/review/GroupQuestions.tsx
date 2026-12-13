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
  const pending = Object.values(jobs).flatMap(job => {
    if (!job.issue) return [];
    const group = session.groups?.find(g => g.queue === job.index);
    const row = session.rows.find(r => r.queue === job.index);
    if (!group && !row) return [];
    const id = `${job.index}/${job.questionId ?? job.finishedAt}`;
    return [{ id, job, name: group?.name ?? row?.name, file: group?.file }];
  });
  const [selected, setSelected] = useState("");
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [open, setOpen] = useState(false);
  const [sending, setSending] = useState(false);
  const current = pending.find(q => q.id === selected) ?? pending[0];
  const key = current?.id;
  useEffect(() => { setOpen(!!key); }, [key]);
  if (!current) return null;
  const { job, id: draftKey } = current;
  const answer = answers[draftKey] ?? "";
  const change = (text: string) => setAnswers(prev => ({ ...prev, [draftKey]: text }));
  const submit = async () => {
    if (!job.issue || !answer.trim() || sending) return;
    const { classId, id } = session.homework;
    const issue = job.issue;
    setSending(true);
    await feedback.run("Sending answer…", () =>
      api.answerGradingQuestion(classId, id, session.generation, job.index, issue, answer.trim(), job.questionId), "Answer sent");
    setSending(false);
  };

  return <>
    <Chip icon={<HelpOutlineRounded />} color="warning" onClick={() => setOpen(true)}
      label={pending.length === 1 ? "1 question" : `${pending.length} questions`} />
    <Dialog open={open} fullWidth maxWidth="sm" onClose={() => !sending && setOpen(false)}>
      <DialogTitle>Grading questions</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2.5}>
          {pending.length > 1 && <TextField select label="Submission" value={current.id}
            onChange={e => setSelected(e.target.value)} disabled={sending}>
            {pending.map(q => <MenuItem key={q.id} value={q.id}>{q.name}{q.file && ` · ${q.file}`}</MenuItem>)}
          </TextField>}
          <div>
            <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{current.name}</Typography>
            {current.file && <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: "anywhere" }}>{current.file}</Typography>}
          </div>
          <Alert severity="warning" sx={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
            <Typography sx={{ fontWeight: 600 }}>{job.identifyOnly ? "Identify group members" : "Instructor clarification"}</Typography>
            {job.issue}
          </Alert>
          {!!session.groupRoster?.length && <Autocomplete options={session.groupRoster} value={null} blurOnSelect
            getOptionLabel={s => [s.name, s.studentId].filter(Boolean).join(" · ")}
            onChange={(_, s) => { if (s) change([answer, [s.name, s.studentId].filter(Boolean).join(" · ")].filter(Boolean).join("\n")); }}
            renderInput={params => <TextField {...params} label="Add a student from the class roster" />} />}
          <TextField multiline minRows={4} maxRows={9} label="Your answer" value={answer}
            onChange={e => change(e.target.value)}
            helperText={job.questionId ? "Grading will continue with your answer." : "The answer will be used to review this submission again."} />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button disabled={sending} onClick={() => setOpen(false)}>Later</Button>
        <Button variant="contained" disabled={sending || !answer.trim()} onClick={submit}>Send answer</Button>
      </DialogActions>
    </Dialog>
  </>;
}
