import { useCallback, useEffect, useState } from "react";
import { Box, Button, Card, CardActionArea, Chip, Skeleton, Stack, Typography } from "@mui/material";
import AddRounded from "@mui/icons-material/AddRounded";
import SchoolRounded from "@mui/icons-material/SchoolRounded";
import GroupsRounded from "@mui/icons-material/GroupsRounded";
import AssignmentRounded from "@mui/icons-material/AssignmentRounded";
import HistoryEduRounded from "@mui/icons-material/HistoryEduRounded";
import { AnimatePresence } from "motion/react";
import { useNavigate } from "react-router-dom";
import { api, errorText } from "../api/client";
import type { ClassInfo, Homework } from "../api/types";
import { EmptyState, Page, PageHeader, Reveal } from "../components/AppShell";
import { HomeworkCard } from "../components/HomeworkCard";
import { ClassDialog } from "../components/ClassDialog";
import { useFeedback } from "../components/Feedback";

const termColor: Record<string, string> = { Fall: "#E8710A", Spring: "#1E8E3E", Summer: "#F9AB00", Winter: "#1A73E8" };

export function ClassesPage() {
  const navigate = useNavigate();
  const feedback = useFeedback();
  const [data, setData] = useState<{ classes: ClassInfo[]; legacy: Homework[] } | null>(null);
  const [creating, setCreating] = useState(false);

  const load = useCallback(() => {
    api.classes().then(setData).catch((err) => feedback.toast(errorText(err), "error"));
  }, [feedback]);
  useEffect(load, [load]);

  return (
    <Page>
      <PageHeader title="Classes" subtitle="Choose a course offering to grade homework, manage its roster, and export grades."
        actions={<Button variant="contained" size="large" startIcon={<AddRounded />} onClick={() => setCreating(true)}>New class</Button>} />
      {!data ? (
        <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(300px, 1fr))", gap: 2 }}>
          {[0, 1, 2].map((i) => <Skeleton key={i} variant="rounded" height={150} sx={{ borderRadius: 4.5 }} />)}
        </Box>
      ) : data.classes.length === 0 && data.legacy.length === 0 ? (
        <EmptyState icon={<SchoolRounded />} title="No classes yet" body="Create a class and import its roster CSV to start grading."
          action={<Button variant="contained" startIcon={<AddRounded />} onClick={() => setCreating(true)}>New class</Button>} />
      ) : (
        <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(300px, 1fr))", gap: 2 }}>
          <AnimatePresence>
            {data.classes.map((c, i) => (
              <Reveal key={c.id} index={i}>
                <Card sx={{ height: "100%", "&:hover": { boxShadow: 6, transform: "translateY(-2px)", borderColor: "transparent" } }}>
                  <CardActionArea onClick={() => navigate(`/classes/${c.id}`)} sx={{ p: 2.5, height: "100%", alignItems: "flex-start", display: "flex", flexDirection: "column" }}>
                    <Stack direction="row" spacing={1} sx={{ alignItems: "center", mb: 1.5 }}>
                      {c.term && <Chip size="small" label={`${c.term} ${c.year}`} sx={{ bgcolor: termColor[c.term] + "22", color: termColor[c.term] }} />}
                      <Typography variant="overline" color="text.secondary">{c.courseNumber}</Typography>
                    </Stack>
                    <Typography variant="h6" sx={{ mb: 2, lineHeight: 1.3 }}>{c.name || c.label}</Typography>
                    <Box sx={{ flex: 1 }} />
                    <Stack direction="row" spacing={2} color="text.secondary">
                      <Stack sx={{ alignItems: "center" }} direction="row" spacing={0.5}><GroupsRounded fontSize="small" /><Typography variant="body2">{c.size} students</Typography></Stack>
                      <Stack sx={{ alignItems: "center" }} direction="row" spacing={0.5}><AssignmentRounded fontSize="small" /><Typography variant="body2">{c.homeworks ?? 0} homework</Typography></Stack>
                    </Stack>
                  </CardActionArea>
                </Card>
              </Reveal>
            ))}
          </AnimatePresence>
        </Box>
      )}
      {data && data.legacy.length > 0 && (
        <Box sx={{ mt: 5 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: "center", mb: 1.5 }}>
            <HistoryEduRounded color="action" />
            <Typography variant="h6">Legacy homework</Typography>
            <Typography variant="body2" color="text.secondary">Recorded before classes were introduced</Typography>
          </Stack>
          <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(260px, 1fr))", gap: 1.5 }}>
            {data.legacy.map((hw, i) => (
              <Reveal key={hw.id} index={i}>
                <HomeworkCard classId={0} homework={hw} onChanged={load}>
                  <CardActionArea onClick={() => navigate(`/classes/0/homeworks/${encodeURIComponent(hw.id)}`)} sx={{ p: 2, pr: 6 }}>
                    <Typography sx={{ fontWeight: 600 }}>{hw.name}</Typography>
                    <Typography variant="body2" color="text.secondary">{hw.id} · {hw.totalPoints} points</Typography>
                  </CardActionArea>
                </HomeworkCard>
              </Reveal>
            ))}
          </Box>
        </Box>
      )}
      <ClassDialog open={creating} onClose={() => setCreating(false)} onSaved={(c) => { setCreating(false); navigate(`/classes/${c.id}`); }} />
    </Page>
  );
}
