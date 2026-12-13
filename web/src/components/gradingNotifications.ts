import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import graderIcon from "../assets/grader-icon.png";
import { versionedURL } from "../api/client";
import { useFeedback } from "./Feedback";

export interface GradingCompleteEvent {
  id: number;
  classId: number;
  classLabel?: string;
  homeworkId: string;
  homeworkName: string;
  groupWork?: boolean;
  graded: number;
  identified?: number;
  failed: number;
  needsInput?: number;
  canceled?: number;
  title: string;
  body: string;
}

const STORAGE_KEY = "grader.notifications.gradingComplete";
const CHANGE_EVENT = "grader:notifications-changed";

export type BrowserNotificationPermission = NotificationPermission | "unsupported";

export function isGradingNotificationsEnabled(): boolean {
  try {
    return localStorage.getItem(STORAGE_KEY) !== "false";
  } catch {
    return true;
  }
}

export function setGradingNotificationsEnabled(enabled: boolean) {
  try {
    localStorage.setItem(STORAGE_KEY, enabled ? "true" : "false");
  } catch {
    // Ignore storage errors in restricted browsing contexts.
  }
  window.dispatchEvent(new Event(CHANGE_EVENT));
}

export function browserNotificationPermission(): BrowserNotificationPermission {
  if (typeof window === "undefined" || typeof Notification === "undefined") {
    return "unsupported";
  }
  return Notification.permission;
}

export async function requestBrowserNotificationPermission(): Promise<BrowserNotificationPermission> {
  if (!isGradingNotificationsEnabled()) return browserNotificationPermission();
  if (typeof window === "undefined" || typeof Notification === "undefined") {
    return "unsupported";
  }
  if (Notification.permission !== "default") {
    return Notification.permission;
  }
  try {
    const result = await Notification.requestPermission();
    window.dispatchEvent(new Event(CHANGE_EVENT));
    return result;
  } catch {
    return browserNotificationPermission();
  }
}

export function notifyGradingComplete(
  event: GradingCompleteEvent,
  onNavigate: (path: string) => void,
): boolean {
  if (!isGradingNotificationsEnabled()) return false;
  if (typeof window === "undefined" || typeof Notification === "undefined") return false;
  if (Notification.permission !== "granted") return false;
  try {
    const body = event.classLabel ? `${event.classLabel} · ${event.body}` : event.body;
    const notification = new Notification(event.title, {
      body,
      icon: graderIcon,
      tag: `grading-complete-${event.id}`,
    });
    notification.onclick = () => {
      window.focus();
      onNavigate(`/classes/${event.classId}/homeworks/${encodeURIComponent(event.homeworkId)}`);
      notification.close();
    };
    return true;
  } catch {
    return false;
  }
}

export function useGradingNotificationSettings() {
  const [enabled, setEnabledState] = useState(isGradingNotificationsEnabled);
  const [permission, setPermission] = useState<BrowserNotificationPermission>(browserNotificationPermission);

  const sync = useCallback(() => {
    setEnabledState(isGradingNotificationsEnabled());
    setPermission(browserNotificationPermission());
  }, []);

  useEffect(() => {
    window.addEventListener(CHANGE_EVENT, sync);
    window.addEventListener("storage", sync);
    window.addEventListener("focus", sync);
    document.addEventListener("visibilitychange", sync);
    return () => {
      window.removeEventListener(CHANGE_EVENT, sync);
      window.removeEventListener("storage", sync);
      window.removeEventListener("focus", sync);
      document.removeEventListener("visibilitychange", sync);
    };
  }, [sync]);

  const setEnabled = useCallback((next: boolean) => {
    setGradingNotificationsEnabled(next);
    if (next) {
      void requestBrowserNotificationPermission();
    }
  }, []);

  const requestPermission = useCallback(async () => {
    const result = await requestBrowserNotificationPermission();
    setPermission(result);
    return result;
  }, []);

  return { enabled, permission, setEnabled, requestPermission };
}

/** Subscribes to gradebook-wide grading completion events and notifies the user. */
export function useGradingNotifications(ready: boolean, generation: string | undefined) {
  const navigate = useNavigate();
  const feedback = useFeedback();

  useEffect(() => {
    if (!ready || !generation) return;
    const source = new EventSource(versionedURL("/api/grading/events"));
    const onComplete = (e: Event) => {
      let payload: GradingCompleteEvent;
      try {
        payload = JSON.parse((e as MessageEvent).data) as GradingCompleteEvent;
      } catch {
        return;
      }
      if (!isGradingNotificationsEnabled()) return;
      const severity = payload.failed > 0 && payload.graded === 0 && !payload.identified
        ? "error"
        : (payload.needsInput ?? 0) > 0
          ? "info"
          : "success";
      feedback.toast(`${payload.title} — ${payload.body}`, severity);
      notifyGradingComplete(payload, navigate);
    };
    source.addEventListener("gradingComplete", onComplete);
    return () => {
      source.removeEventListener("gradingComplete", onComplete);
      source.close();
    };
  }, [ready, generation, navigate, feedback]);
}
