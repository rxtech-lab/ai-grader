import { useState, type ReactNode } from "react";
import { Card, IconButton, ListItemIcon, Menu, MenuItem, type CardProps } from "@mui/material";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import DriveFileRenameOutlineRounded from "@mui/icons-material/DriveFileRenameOutlineRounded";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import ReplayRounded from "@mui/icons-material/ReplayRounded";
import RuleRounded from "@mui/icons-material/RuleRounded";
import { useNavigate } from "react-router-dom";
import { api, hwPath } from "../api/client";
import type { Homework } from "../api/types";
import { useFeedback } from "./Feedback";
import { PromptDialog } from "./common";

export function HomeworkCard({ classId, homework, onChanged, children, sx }: {
  classId: number; homework: Homework; onChanged: () => void; children: ReactNode; sx?: CardProps["sx"];
}) {
  const navigate = useNavigate();
  const feedback = useFeedback();
  const [menu, setMenu] = useState<{ anchor: HTMLElement } | { left: number; top: number } | null>(null);
  const anchor = menu && "anchor" in menu ? menu.anchor : null;
  const position = menu && "left" in menu ? menu : undefined;
  const [renaming, setRenaming] = useState(false);
  const path = `/classes/${classId}/homeworks/${encodeURIComponent(homework.id)}`;

  const remove = async () => {
    setMenu(null);
    const confirmation = await feedback.confirmDelete(hwPath(classId, homework.id), homework.name, "The homework and its grades will be hidden from the gradebook.");
    if (!confirmation) return;
    if (await feedback.run("Deleting homework…", async () => {
      await api.deleteHomework(classId, homework.id, confirmation);
      return true;
    }, "Homework moved to Recycle Bin")) onChanged();
  };
  const rename = async (name: string) => {
    setRenaming(false);
    if (await feedback.run("Renaming homework…", async () => {
      await api.renameHomework(classId, homework.id, name);
      return true;
    }, "Homework renamed")) onChanged();
  };

  return <Card sx={[{ position: "relative" }, ...(Array.isArray(sx) ? sx : sx ? [sx] : [])]} onContextMenu={(e) => {
    if (e.defaultPrevented) return;
    e.preventDefault();
    setMenu({ left: e.clientX, top: e.clientY });
  }}>
    {children}
    <IconButton aria-label={`Actions for ${homework.name}`} aria-haspopup="menu" aria-expanded={!!menu}
      sx={{ position: "absolute", top: 8, right: 8 }} onClick={(e) => setMenu({ anchor: e.currentTarget })}>
      <MoreVertRounded />
    </IconButton>
    <Menu anchorEl={anchor} anchorReference={position ? "anchorPosition" : "anchorEl"} anchorPosition={position} open={!!menu} onClose={() => setMenu(null)}>
      <MenuItem onClick={() => { setMenu(null); navigate(`${path}?action=regrade`); }}>
        <ListItemIcon><ReplayRounded fontSize="small" /></ListItemIcon>Regrade
      </MenuItem>
      <MenuItem onClick={() => { setMenu(null); navigate(`${path}/rubric`); }}>
        <ListItemIcon><RuleRounded fontSize="small" /></ListItemIcon>Edit rubric
      </MenuItem>
      <MenuItem onClick={() => { setMenu(null); setRenaming(true); }}>
        <ListItemIcon><DriveFileRenameOutlineRounded fontSize="small" /></ListItemIcon>Rename
      </MenuItem>
      <MenuItem onClick={remove} sx={{ color: "error.main" }}>
        <ListItemIcon><DeleteOutlineRounded fontSize="small" color="error" /></ListItemIcon>Delete
      </MenuItem>
    </Menu>
    <PromptDialog open={renaming} title="Rename homework" label="Homework name" initial={homework.name} onClose={() => setRenaming(false)} onSubmit={rename} />
  </Card>;
}
