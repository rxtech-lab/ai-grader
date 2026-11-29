import { alpha, createTheme } from "@mui/material/styles";

// Material 3 inspired tonal theme tuned for a dense desktop grading app.
export function makeTheme(mode: "light" | "dark") {
  const dark = mode === "dark";
  const primary = dark ? "#A8C7FA" : "#3B5BA9";
  return createTheme({
    palette: {
      mode,
      primary: { main: primary, contrastText: dark ? "#0B1D3F" : "#FFFFFF" },
      secondary: { main: dark ? "#C2C9E0" : "#565E71" },
      success: { main: dark ? "#7FD69A" : "#2E7D4F" },
      warning: { main: dark ? "#F4C66B" : "#9A6B00" },
      error: { main: dark ? "#FFB4AB" : "#BA1A1A" },
      background: { default: dark ? "#111318" : "#F7F8FC", paper: dark ? "#1B1E25" : "#FFFFFF" },
      divider: dark ? alpha("#C4C6D0", 0.14) : alpha("#44474F", 0.12),
    },
    shape: { borderRadius: 14 },
    typography: {
      fontFamily: '"Roboto Flex Variable", "Roboto", system-ui, -apple-system, "Segoe UI", sans-serif',
      h4: { fontWeight: 600, letterSpacing: -0.5 },
      h5: { fontWeight: 600, letterSpacing: -0.25 },
      h6: { fontWeight: 600 },
      button: { textTransform: "none", fontWeight: 600, letterSpacing: 0.1 },
      overline: { fontWeight: 700, letterSpacing: 1 },
    },
    components: {
      MuiButton: { defaultProps: { disableElevation: true }, styleOverrides: { root: { borderRadius: 999, paddingInline: 18 } } },
      MuiFab: { styleOverrides: { root: { borderRadius: 16, textTransform: "none" } } },
      MuiCard: {
        defaultProps: { variant: "outlined" },
        styleOverrides: { root: { borderRadius: 18, transition: "box-shadow .2s, transform .2s, border-color .2s" } },
      },
      MuiPaper: { styleOverrides: { rounded: { borderRadius: 18 } } },
      MuiDialog: { styleOverrides: { paper: { borderRadius: 28, backgroundImage: "none" } } },
      MuiDialogTitle: { styleOverrides: { root: { fontWeight: 600, paddingTop: 24 } } },
      MuiChip: { styleOverrides: { root: { fontWeight: 600 } } },
      MuiTooltip: { styleOverrides: { tooltip: { fontSize: 13, borderRadius: 10, padding: "8px 12px", maxWidth: 420 } } },
      MuiListItemButton: { styleOverrides: { root: { borderRadius: 12 } } },
      MuiTab: { styleOverrides: { root: { textTransform: "none", fontWeight: 600, minHeight: 48 } } },
      MuiTextField: { defaultProps: { fullWidth: true } },
      MuiLinearProgress: { styleOverrides: { root: { borderRadius: 99, height: 6 } } },
    },
  });
}
