import { useEffect, useId, useState } from "react";
import { Box, Button, ListSubheader, Menu, MenuItem } from "@mui/material";
import CheckRounded from "@mui/icons-material/CheckRounded";
import ExpandMoreRounded from "@mui/icons-material/ExpandMoreRounded";
import { api, errorText } from "../api/client";
import type { ChatAgent, ChatSelection, Model } from "../api/types";
import { useSettings } from "./SettingsContext";

const agentOrder: ChatAgent[] = ["claude", "codex"];
export const agentNames: Record<ChatAgent, string> = { claude: "Claude Code", codex: "Codex" };

export function useChatSelection(purpose: "assistant" | "export") {
  const settings = useSettings();
  const key = `grader.${purpose}`;
  const [selection, setSelection] = useState<ChatSelection>(() => {
    const agent = sessionStorage.getItem(key + ".agent") === "claude" ? "claude" : "codex";
    return { agent, model: sessionStorage.getItem(`${key}.${agent}.model`) ?? "" };
  });
  const select = (next: ChatSelection) => {
    setSelection(next);
    sessionStorage.setItem(key + ".agent", next.agent);
    sessionStorage.setItem(`${key}.${next.agent}.model`, next.model);
  };
  const enabled = {
    codex: !!(purpose === "assistant" ? settings?.chat : settings?.exportChat),
    claude: !!(purpose === "assistant" ? settings?.claudeChat : settings?.claudeExportChat),
  };
  return { selection, select, enabled, available: enabled[selection.agent], ready: !!settings, gradingModel: settings?.model };
}

function useModelCatalog(agent: ChatAgent, open: boolean) {
  const [models, setModels] = useState<Model[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!open || models) return;
    const controller = new AbortController();
    setError("");
    api.models(agent, controller.signal).then(setModels).catch((err) => {
      if (!controller.signal.aborted) setError(errorText(err));
    });
    return () => controller.abort();
  }, [agent, open, models]);
  return { models, error };
}

export function ChatModelPicker({ picker, disabled }: { picker: ReturnType<typeof useChatSelection>; disabled: boolean }) {
  const { selection, select, enabled, ready, gradingModel } = picker;
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const menuId = useId();
  const catalogs = {
    codex: useModelCatalog("codex", !!anchor && enabled.codex),
    claude: useModelCatalog("claude", !!anchor && enabled.claude),
  };
  const modelName = (agent: ChatAgent, id: string) => catalogs[agent].models?.find((m) => m.id === id)?.name || id;
  const codexDefault = gradingModel && gradingModel !== "codex" ? modelName("codex", gradingModel) : "";
  const selectedName = selection.model ? modelName(selection.agent, selection.model) : (selection.agent === "codex" && codexDefault) || "Default";
  const label = `${agentNames[selection.agent]} · ${selectedName}`;
  return (
    <>
      <Button size="small" disabled={disabled || !ready} endIcon={<ExpandMoreRounded />} aria-label={`Choose agent and model, ${label}`}
        aria-haspopup="menu" aria-expanded={!!anchor} aria-controls={anchor ? menuId : undefined}
        onClick={(e) => setAnchor(e.currentTarget)} sx={{ minWidth: 0, px: 1, "& .MuiButton-endIcon": { ml: 0.25 } }}>
        <Box component="span" sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{label}</Box>
      </Button>
      <Menu id={menuId} anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}
        anchorOrigin={{ vertical: "top", horizontal: "right" }} transformOrigin={{ vertical: "bottom", horizontal: "right" }}
        slotProps={{ list: { "aria-label": "Agent and model" }, paper: { sx: { minWidth: 225, maxWidth: "calc(100vw - 32px)", maxHeight: "min(420px, 65dvh)" } } }}>
        {agentOrder.flatMap((agent) => {
          const { models, error } = catalogs[agent];
          const options = [{ id: "", name: agent === "codex" && codexDefault ? `Default (${codexDefault})` : "Default" }, ...(models ?? [])];
          if (selection.agent === agent && selection.model && !options.some((m) => m.id === selection.model)) {
            options.push({ id: selection.model, name: selection.model });
          }
          return [
            <ListSubheader key={agent} disableSticky sx={{ lineHeight: "32px", fontSize: 12, fontWeight: 700 }}>{agentNames[agent]}</ListSubheader>,
            ...(enabled[agent] ? options.map(({ id, name }) => {
              const checked = selection.agent === agent && selection.model === id;
              return <MenuItem key={`${agent}-${id}`} role="menuitemradio" aria-label={`${agentNames[agent]} · ${name || id}`} aria-checked={checked} selected={checked}
                onClick={() => { select({ agent, model: id }); setAnchor(null); }} sx={{ gap: 2, justifyContent: "space-between" }}>
                {name || id}{checked && <CheckRounded color="primary" fontSize="small" />}
              </MenuItem>;
            }) : []),
            !enabled[agent] || !models ? <MenuItem key={`${agent}-status`} disabled title={error || undefined}>
              {!enabled[agent] ? "Unavailable" : error ? "Model list unavailable" : "Loading models…"}
            </MenuItem> : null,
          ];
        })}
      </Menu>
    </>
  );
}
