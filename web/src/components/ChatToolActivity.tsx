import { useId, useState } from "react";
import { Box, ButtonBase, Collapse, Typography } from "@mui/material";
import BuildRounded from "@mui/icons-material/BuildRounded";
import CheckCircleOutlineRounded from "@mui/icons-material/CheckCircleOutlineRounded";
import ErrorOutlineRounded from "@mui/icons-material/ErrorOutlineRounded";
import KeyboardArrowDownRounded from "@mui/icons-material/KeyboardArrowDownRounded";
import PendingOutlined from "@mui/icons-material/PendingOutlined";
import RemoveCircleOutlineRounded from "@mui/icons-material/RemoveCircleOutlineRounded";

export interface ChatToolCall {
  text: string;
  id?: string;
  status?: "running" | "succeeded" | "failed";
}

const statuses = {
  running: { label: "Running", color: "primary.main", Icon: PendingOutlined },
  succeeded: { label: "Succeeded", color: "success.main", Icon: CheckCircleOutlineRounded },
  failed: { label: "Failed", color: "error.main", Icon: ErrorOutlineRounded },
  interrupted: { label: "Interrupted", color: "text.secondary", Icon: RemoveCircleOutlineRounded },
};

export function ChatToolActivity({ calls, streaming }: { calls: ChatToolCall[]; streaming: boolean }) {
  const [expanded, setExpanded] = useState(false);
  const panel = useId();
  if (!calls.length) return null;
  const steps = calls.map(({ text, status }, index) => ({
    label: text.replace(/^Using /, ""),
    status: status === "running" && !streaming ? "interrupted" as const : status,
    key: index,
  }));
  const running = steps.some((step) => step.status === "running");
  const summary = (Object.keys(statuses) as (keyof typeof statuses)[]).flatMap((status) => {
    const count = steps.filter((step) => step.status === status).length;
    return count ? [`${count} ${statuses[status].label.toLowerCase()}`] : [];
  });

  return (
    <Box sx={{ mt: 1, border: 1, borderColor: "divider", borderRadius: 2, bgcolor: "action.hover", overflow: "hidden" }}>
      <ButtonBase aria-expanded={expanded} aria-controls={panel} onClick={() => setExpanded(!expanded)}
        sx={{ display: "flex", width: "100%", minHeight: 44, textAlign: "left", gap: 1.25, px: 1.25, py: 0.75,
          "&:hover, &.Mui-focusVisible": { bgcolor: "action.selected" } }}>
        <BuildRounded sx={{ fontSize: 16, color: running ? "primary.main" : "text.secondary" }} />
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="body2" noWrap sx={{ fontWeight: 600 }}>{steps.at(-1)?.label}</Typography>
          <Typography variant="caption" color="text.secondary">
            {[`${calls.length} tool ${calls.length === 1 ? "call" : "calls"}`, ...summary].join(" · ")}
          </Typography>
        </Box>
        <KeyboardArrowDownRounded sx={{ fontSize: 18, color: "text.secondary", transform: expanded ? "rotate(180deg)" : undefined }} />
      </ButtonBase>
      <Collapse id={panel} in={expanded}>
        <Box component="ol" aria-label="Tool calls" sx={{ listStyle: "none", p: 0, px: 1.25, m: 0, mb: 0.75 }}>
          {steps.map(({ label, status, key }) => {
            const { Icon, color, label: statusLabel } = status ? statuses[status] : { Icon: BuildRounded, color: "text.secondary", label: "" };
            return (
              <Box component="li" key={key} sx={{ display: "flex", alignItems: "baseline", gap: 1, py: 0.75, borderTop: 1, borderColor: "divider" }}>
                <Icon sx={{ alignSelf: "center", flexShrink: 0, fontSize: 16, color }} />
                <Typography variant="body2" sx={{ flex: 1, overflowWrap: "anywhere" }}>{label}</Typography>
                {statusLabel && <Typography variant="caption" sx={{ color }}>{statusLabel}</Typography>}
              </Box>
            );
          })}
        </Box>
      </Collapse>
    </Box>
  );
}
