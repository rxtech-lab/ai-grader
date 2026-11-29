import { Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Divider, Stack, Typography } from "@mui/material";
import type { Homework, Question } from "../api/types";
import { MessageMarkdown } from "../components/ChatParts";
import { fmt } from "../components/common";

/** Shows the homework's original question text. Pass `index` to show a single question, or null for all of them. */
export function QuestionDialog({ homework, index, onClose }: { homework: Homework; index: number | null; onClose: () => void }) {
  const single = index !== null ? homework.questions[index] : null;
  const shown = single ? [{ q: single, i: index! }] : homework.questions.map((q, i) => ({ q, i }));
  return (
    <Dialog open onClose={onClose} maxWidth="md" fullWidth scroll="paper" aria-labelledby="question-dialog-title">
      <DialogTitle id="question-dialog-title">
        {single ? `Q${index! + 1} · ${single.title}` : homework.name}
        <Typography color="text.secondary">
          {single ? `${fmt(single.totalPoints)} points` : `${homework.questions.length} questions · ${fmt(homework.totalPoints)} points`}
        </Typography>
      </DialogTitle>
      <DialogContent dividers>
        {!single && homework.description.trim() && (
          <Box sx={{ mb: 2 }}><MessageMarkdown text={homework.description} /></Box>
        )}
        <Stack spacing={2.5} divider={<Divider flexItem />}>
          {shown.map(({ q, i }) => <QuestionBody key={i} question={q} prefix={`Q${i + 1}`} showTitle={!single} />)}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}><Button onClick={onClose}>Close</Button></DialogActions>
    </Dialog>
  );
}

function QuestionBody({ question: q, prefix, showTitle }: { question: Question; prefix: string; showTitle: boolean }) {
  return (
    <Box>
      {showTitle && (
        <Stack direction="row" spacing={1} sx={{ alignItems: "center", mb: 0.5 }}>
          <Typography sx={{ fontWeight: 700, flex: 1 }}>{prefix} · {q.title}</Typography>
          <Chip size="small" variant="outlined" label={`${fmt(q.totalPoints)} pts`} />
        </Stack>
      )}
      {q.description.trim()
        ? <MessageMarkdown text={q.description} />
        : !q.questions?.length && <Typography color="text.secondary">No question text.</Typography>}
      {q.options && q.options.length > 0 && (
        <Box component="ol" type="A" sx={{ pl: 3, my: 1 }}>
          {q.options.map((o, i) => <li key={i}><Typography variant="body2">{o}</Typography></li>)}
        </Box>
      )}
      {q.answer?.trim() && (
        <Box sx={{ mt: 1.5, p: 1.5, borderRadius: 2, bgcolor: "action.hover" }}>
          <Typography variant="overline" color="text.secondary">Reference answer</Typography>
          <MessageMarkdown text={q.answer} />
        </Box>
      )}
      {q.questions && q.questions.length > 0 && (
        <Stack spacing={2} sx={{ mt: 1.5, pl: 2, borderLeft: 2, borderColor: "divider" }}>
          {q.questions.map((sub, i) => <QuestionBody key={i} question={sub} prefix={`${prefix}.${i + 1}`} showTitle />)}
        </Stack>
      )}
    </Box>
  );
}
