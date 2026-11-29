import { useState, type ReactNode } from "react";
import { Box, ButtonBase, IconButton, Tooltip, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import SchoolRounded from "@mui/icons-material/SchoolRounded";
import PeopleAltRounded from "@mui/icons-material/PeopleAltRounded";
import IosShareRounded from "@mui/icons-material/IosShareRounded";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import SettingsRounded from "@mui/icons-material/SettingsRounded";
import { motion } from "motion/react";
import { useLocation, useNavigate } from "react-router-dom";
import graderIcon from "../assets/grader-icon.png";
import { SettingsDialog } from "./SettingsDialog";
import { AssistantProvider } from "./AssistantWindow";

const destinations = [
  { path: "/", label: "Classes", icon: <SchoolRounded />, match: (p: string) => p === "/" || p.startsWith("/classes") || p.startsWith("/legacy") },
  { path: "/students", label: "Students", icon: <PeopleAltRounded />, match: (p: string) => p.startsWith("/students") },
  { path: "/export", label: "Export", icon: <IosShareRounded />, match: (p: string) => p.startsWith("/export") },
  { path: "/recycle-bin", label: "Recycle Bin", icon: <DeleteOutlineRounded />, match: (p: string) => p === "/recycle-bin" },
];

/** Material 3 navigation rail with the page content beside it. */
export function AppShell({ children }: { children: ReactNode }) {
  const location = useLocation();
  const navigate = useNavigate();
  const [settingsOpen, setSettingsOpen] = useState(false);
  return (
    <Box sx={{ display: "flex", height: "100vh", overflow: "hidden" }}>
      <Box component="nav" sx={{ width: 88, flexShrink: 0, display: "flex", flexDirection: "column", alignItems: "center", py: 2, gap: 1.5,
        bgcolor: (t) => (t.palette.mode === "dark" ? "#14161C" : "#EEF0F7") }}>
        <Box component="img" src={graderIcon} alt="AI Grader" width={48} height={48} sx={{ mb: 2 }} />
        {destinations.map((d) => {
          const active = d.match(location.pathname);
          return (
            <ButtonBase key={d.path} onClick={() => navigate(d.path)} sx={{ flexDirection: "column", gap: 0.5, width: 72, py: 0.5, borderRadius: 4 }} disableRipple>
              <Box sx={{ position: "relative", width: 56, height: 32, display: "grid", placeItems: "center", color: active ? "primary.main" : "text.secondary" }}>
                {active && (
                  <motion.div layoutId="nav-pill" transition={{ type: "spring", stiffness: 500, damping: 35 }}
                    style={{ position: "absolute", inset: 0, borderRadius: 16 }}>
                    <Box sx={{ width: "100%", height: "100%", borderRadius: 4, bgcolor: (t) => alpha(t.palette.primary.main, 0.18) }} />
                  </motion.div>
                )}
                <Box sx={{ position: "relative", display: "flex" }}>{d.icon}</Box>
              </Box>
              <Typography sx={{ fontWeight: active ? 700 : 500 }} variant="caption" color={active ? "text.primary" : "text.secondary"}>{d.label}</Typography>
            </ButtonBase>
          );
        })}
        <Box sx={{ flex: 1 }} />
        <Tooltip title="Settings" placement="right">
          <IconButton onClick={() => setSettingsOpen(true)}><SettingsRounded /></IconButton>
        </Tooltip>
      </Box>
      <AssistantProvider>
        <Box component="main" sx={{ flex: 1, minWidth: 0, overflow: "auto", position: "relative" }}>{children}</Box>
      </AssistantProvider>
      <SettingsDialog open={settingsOpen} onClose={() => setSettingsOpen(false)} />
    </Box>
  );
}

/** Animated page container. */
export function Page({ children, full }: { children: ReactNode; full?: boolean }) {
  return (
    <motion.div initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.25, ease: [0.2, 0, 0, 1] }}
      style={full ? { height: "100%", display: "flex", flexDirection: "column" } : undefined}>
      {full ? children : <Box sx={{ maxWidth: 1280, mx: "auto", px: 4, pt: 4, pb: 10 }}>{children}</Box>}
    </motion.div>
  );
}

export function PageHeader({ title, subtitle, actions, back }: { title: ReactNode; subtitle?: ReactNode; actions?: ReactNode; back?: ReactNode }) {
  return (
    <Box sx={{ display: "flex", alignItems: "flex-start", gap: 2, mb: 3, flexWrap: "wrap" }}>
      {back}
      <Box sx={{ flex: 1, minWidth: 240 }}>
        <Typography variant="h4">{title}</Typography>
        {subtitle && <Typography color="text.secondary" sx={{ mt: 0.5 }}>{subtitle}</Typography>}
      </Box>
      <Box sx={{ display: "flex", gap: 1, flexWrap: "wrap", alignItems: "center" }}>{actions}</Box>
    </Box>
  );
}

/** Staggered fade-in for list and grid items. */
export function Reveal({ children, index = 0 }: { children: ReactNode; index?: number }) {
  return (
    <motion.div layout initial={{ opacity: 0, y: 10, scale: 0.98 }} animate={{ opacity: 1, y: 0, scale: 1 }}
      exit={{ opacity: 0, scale: 0.96 }} transition={{ duration: 0.25, delay: Math.min(index, 12) * 0.035, ease: [0.2, 0, 0, 1] }}>
      {children}
    </motion.div>
  );
}

export function EmptyState({ icon, title, body, action }: { icon: ReactNode; title: string; body?: string; action?: ReactNode }) {
  return (
    <Box sx={{ textAlign: "center", py: 10, color: "text.secondary" }}>
      <Box sx={{ fontSize: 56, mb: 1, "& svg": { fontSize: 56 }, opacity: 0.6 }}>{icon}</Box>
      <Typography variant="h6" color="text.primary">{title}</Typography>
      {body && <Typography sx={{ mt: 1, maxWidth: 440, mx: "auto" }}>{body}</Typography>}
      {action && <Box sx={{ mt: 3 }}>{action}</Box>}
    </Box>
  );
}
