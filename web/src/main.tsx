import { StrictMode, useMemo } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Route, Routes, useLocation } from "react-router-dom";
import { CssBaseline, ThemeProvider, useMediaQuery } from "@mui/material";
import { AnimatePresence } from "motion/react";
import "@fontsource-variable/roboto-flex";
import "./global.css";
import { makeTheme } from "./theme";
import { FeedbackProvider } from "./components/Feedback";
import { PickerProvider } from "./components/FilePicker";
import { SettingsProvider } from "./components/SettingsContext";
import { PasskeyPage } from "./components/DatabaseDialog";
import { AppShell } from "./components/AppShell";
import { ClassesPage } from "./pages/ClassesPage";
import { ClassPage } from "./pages/ClassPage";
import { HomeworkPage } from "./pages/HomeworkPage";
import { RubricEditorPage } from "./pages/RubricEditorPage";
import { RecycleBinPage } from "./pages/RecycleBinPage";
import { StudentsPage } from "./pages/StudentsPage";
import { ExportChatPage } from "./pages/ExportChatPage";
import { AssistantPage } from "./pages/AssistantPage";

function AnimatedRoutes() {
  const location = useLocation();
  return (
    <AnimatePresence mode="wait">
      <Routes location={location} key={location.pathname}>
        <Route path="/" element={<ClassesPage />} />
        <Route path="/classes/:cid" element={<ClassPage />} />
        <Route path="/classes/:cid/new-homework" element={<RubricEditorPage />} />
        <Route path="/classes/:cid/homeworks/:hid" element={<HomeworkPage />} />
        <Route path="/classes/:cid/homeworks/:hid/rubric" element={<RubricEditorPage />} />
        <Route path="/recycle-bin" element={<RecycleBinPage />} />
        <Route path="/students" element={<StudentsPage />} />
        <Route path="/export" element={<ExportChatPage />} />
        <Route path="/assistant" element={<AssistantPage />} />
      </Routes>
    </AnimatePresence>
  );
}

function App() {
  const dark = useMediaQuery("(prefers-color-scheme: dark)");
  const theme = useMemo(() => makeTheme(dark ? "dark" : "light"), [dark]);
  return (
    <ThemeProvider theme={theme}>
      <CssBaseline />
      {location.pathname === "/passkey" ? <PasskeyPage /> : <SettingsProvider>
        <FeedbackProvider>
          <PickerProvider>
            <BrowserRouter>
              <AppShell>
                <AnimatedRoutes />
              </AppShell>
            </BrowserRouter>
          </PickerProvider>
        </FeedbackProvider>
      </SettingsProvider>}
    </ThemeProvider>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
