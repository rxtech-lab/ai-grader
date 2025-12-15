import type { GradingMessage } from "../../schema";
import { ScrollableBox } from "../scrollable-box";

interface MessageListProps {
  messages: GradingMessage[];
  height: number;
  autoScroll?: boolean;
}

function formatToolInput(input?: Record<string, unknown>): string {
  if (!input || Object.keys(input).length === 0) return "";
  try {
    return JSON.stringify(input, null, 2);
  } catch {
    return String(input);
  }
}

function formatToolResult(result: unknown): string {
  if (typeof result === "string") return result;
  try {
    const str = JSON.stringify(result, null, 2);
    // Truncate very long results
    return str.length > 500 ? str.slice(0, 500) + "..." : str;
  } catch {
    return String(result);
  }
}

function formatMessage(message: GradingMessage): string {
  switch (message.type) {
    case "text":
      return message.content ?? "";
    case "tool_call": {
      const name = message.toolName ?? "unknown";
      const input = formatToolInput(message.toolInput);
      const lines: string[] = [];
      lines.push("┌─ 🔧 Tool Call ─────────────────────────");
      lines.push(`│ ${name}`);
      if (input) {
        lines.push("│ Input:");
        for (const line of input.split("\n")) {
          lines.push(`│   ${line}`);
        }
      }
      lines.push("└────────────────────────────────────────");
      return "\n" + lines.join("\n") + "\n";
    }
    case "tool_result": {
      const name = message.toolName ?? "unknown";
      const result = formatToolResult(message.toolResult);
      const icon = message.isError ? "❌" : "✅";
      const borderColor = message.isError ? "Error" : "Result";
      const lines: string[] = [];
      lines.push(`┌─ ${icon} ${borderColor} ──────────────────────────────`);
      lines.push(`│ ${name}`);
      for (const line of result.split("\n")) {
        lines.push(`│ ${line}`);
      }
      lines.push("└────────────────────────────────────────");
      return lines.join("\n") + "\n";
    }
    default:
      return "";
  }
}

export function MessageList({
  messages,
  height,
  autoScroll = true,
}: MessageListProps) {
  if (messages.length === 0) {
    return null;
  }

  // Convert messages to a single formatted string
  const content = messages.map(formatMessage).join("");

  return (
    <ScrollableBox
      content={content}
      height={height}
      title="Assistant Message"
      autoScroll={autoScroll}
    />
  );
}
