import { useEffect, useState } from "react";
import {
  Alert, Autocomplete, Button, Chip, Dialog, DialogActions, DialogContent,
  DialogTitle, Checkbox, FormControlLabel, FormGroup, Radio, RadioGroup, MenuItem, Stack, TextField, Typography,
} from "@mui/material";
import HelpOutlineRounded from "@mui/icons-material/HelpOutlineRounded";
import { api } from "../api/client";
import type { HomeworkSession, Job } from "../api/types";
import { useFeedback } from "../components/Feedback";

interface Draft { choices: string[]; custom: boolean; text: string }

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
  const [answers, setAnswers] = useState<Record<string, Draft>>({});
  const [open, setOpen] = useState(false);
  const [sending, setSending] = useState(false);
  const current = pending.find(q => q.id === selected) ?? pending[0];
  const key = current?.id;
  useEffect(() => { setOpen(!!key); }, [key]);
  if (!current) return null;
  const { job, id: draftKey } = current;
  const options = job.questionOptions ?? [];
  const draft = answers[draftKey] ?? { choices: [], custom: !job.multiSelect, text: "" };
  const update = (patch: Partial<Draft>) => setAnswers(prev => ({ ...prev, [draftKey]: { ...draft, ...patch } }));
  const showText = !options.length || draft.custom;
  const parts = options.filter(option => draft.choices.includes(option));
  if (showText) parts.push(draft.text.trim());
  const answer = showText && !draft.text.trim() ? "" : parts.join("\n");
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
          {!!options.length && (job.multiSelect ?
            <FormGroup aria-label="Select all that apply">
              <Typography variant="subtitle2">Select all that apply</Typography>
              {options.map(option => <FormControlLabel key={option} label={option}
                control={<Checkbox checked={draft.choices.includes(option)} onChange={(_, checked) =>
                  update({ choices: checked ? [...draft.choices, option] : draft.choices.filter(value => value !== option) })} />} />)}
              <FormControlLabel label="Other" control={<Checkbox checked={draft.custom}
                onChange={(_, custom) => update({ custom })} />} />
            </FormGroup> :
            <RadioGroup aria-label="Select one" value={draft.choices[0] ?? ""}
              onChange={(_, value) => update({ choices: value ? [value] : [], custom: !value })}>
              {options.map(option => <FormControlLabel key={option} value={option} label={option} control={<Radio />} />)}
              <FormControlLabel value="" label="Other" control={<Radio />} />
            </RadioGroup>)}
          {!!session.groupRoster?.length && <Autocomplete options={session.groupRoster} value={null} blurOnSelect
            getOptionLabel={s => [s.name, s.studentId].filter(Boolean).join(" · ")}
            onChange={(_, s) => { if (s) update({ custom: true, choices: job.multiSelect ? draft.choices : [], text: [draft.text, [s.name, s.studentId].filter(Boolean).join(" · ")].filter(Boolean).join("\n") }); }}
            renderInput={params => <TextField {...params} label="Add a student from the class roster" />} />}
          {showText && <TextField multiline minRows={3} maxRows={9} label={options.length ? "Custom answer" : "Your answer"} value={draft.text}
            onChange={e => update({ text: e.target.value })} />}
          <Typography variant="caption" color="text.secondary">{job.questionId ? "Grading will continue with your answer." : "The answer will be used to review this submission again."}</Typography>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button disabled={sending} onClick={() => setOpen(false)}>Later</Button>
        <Button variant="contained" disabled={sending || !answer.trim()} onClick={submit}>Send answer</Button>
      </DialogActions>
    </Dialog>
  </>;
}
