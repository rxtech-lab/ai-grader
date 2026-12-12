import { useEffect, useState } from "react";
import { Alert, Button, List, ListItem, ListItemText, Paper, Skeleton } from "@mui/material";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import RestoreRounded from "@mui/icons-material/RestoreRounded";
import { api, errorText } from "../api/client";
import type { RecycledItem } from "../api/types";
import { EmptyState, Page, PageHeader } from "../components/AppShell";
import { useFeedback } from "../components/Feedback";

const labels = { enrollment: "Class enrollment", class: "Class", homework: "Homework", student: "Student", submission: "Submission", annotation: "Annotation" };

export function RecycleBinPage() {
  const feedback = useFeedback();
  const [items, setItems] = useState<RecycledItem[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    api.recycleBin(controller.signal).then(setItems).catch((err) => {
      if (!controller.signal.aborted) setError(errorText(err));
    });
    return () => controller.abort();
  }, []);

  const restore = async (item: RecycledItem) => {
    const restored = await feedback.run("Restoring…", async () => {
      await api.restore(item);
      return true;
    }, `${labels[item.kind]} restored`);
    if (restored) setItems((current) => current?.filter((x) => x.kind !== item.kind || x.id !== item.id) ?? null);
  };

  return (
    <Page>
      <PageHeader title="Recycle Bin" />
      {error ? <Alert severity="error">{error}</Alert> : !items ? <Skeleton variant="rounded" height={120} /> : items.length === 0 ? (
        <EmptyState icon={<DeleteOutlineRounded />} title="Recycle Bin is empty" />
      ) : (
        <Paper variant="outlined">
          <List disablePadding>
            {items.map((item, i) => (
              <ListItem key={`${item.kind}:${item.id}`} divider={i < items.length - 1}
                secondaryAction={<Button aria-label={`Restore ${item.name}`} startIcon={<RestoreRounded />} onClick={() => restore(item)}>Restore</Button>}
                sx={{ pr: 16 }}>
                <ListItemText primary={item.name} secondary={[
                  labels[item.kind], item.parent, item.deletedAt && new Date(item.deletedAt * 1000).toLocaleString(),
                ].filter(Boolean).join(" · ")} />
              </ListItem>
            ))}
          </List>
        </Paper>
      )}
    </Page>
  );
}
