import { useCallback, useEffect, useRef, useState } from "react";
import { api, errorText, hwPath, versionedURL } from "../api/client";
import type { Grade, HomeworkSession, Job, Row } from "../api/types";

export const ACTIVE = new Set(["grading", "canceling"]);

/** Loads a homework workspace and keeps it current over server-sent events. */
export function useHomeworkSession(classId: number, id: string) {
  const [session, setSession] = useState<HomeworkSession | null>(null);
  const [jobs, setJobs] = useState<Record<number, Job>>({});
  const [error, setError] = useState("");
  const generation = useRef<number | null>(null);

  const reload = useCallback(() => {
    api.homework(classId, id).then((s) => {
      generation.current = s.generation;
      setSession(s);
      setJobs(Object.fromEntries((s.jobs ?? []).map((j) => [j.index, j])));
    }).catch((err) => setError(errorText(err)));
  }, [classId, id]);

  useEffect(() => {
    reload();
    const source = new EventSource(versionedURL(`${hwPath(classId, id)}/events`));
    source.addEventListener("session", (e) => {
      const next = JSON.parse((e as MessageEvent).data) as HomeworkSession;
      if (generation.current !== next.generation) {
        generation.current = next.generation;
        setJobs({});
      } else if (next.groups) {
        setJobs(prev => Object.fromEntries(next.submissions.filter(s => prev[s.index]).map(s => [s.index, prev[s.index]])));
      }
      setSession(next);
      setError("");
    });
    source.addEventListener("job", (e) => {
      const job = JSON.parse((e as MessageEvent).data) as Job;
      setJobs((prev) => ({ ...prev, [job.index]: job }));
    });
    return () => source.close();
  }, [classId, id, reload]);

  return { session, jobs, error, reload };
}

export interface RowView {
  row: Row;
  record: HomeworkSession["records"][number] | null;
  job: Job | null;
  grading: boolean;
  grades: Grade[];
}

/** Merges saved grades with the live grades of a turn in progress. */
export function viewRow(session: HomeworkSession, jobs: Record<number, Job>, row: Row): RowView {
  const record = row.record >= 0 ? session.records[row.record] ?? null : null;
  const job = row.queue >= 0 ? jobs[row.queue] ?? null : null;
  const grading = !!job && ACTIVE.has(job.status);
  const byIndex = new Map<number, Grade>();
  for (const g of record?.grades ?? []) byIndex.set(g.index, g);
  if (grading && !session.homework.groupWork) for (const g of job!.grades) byIndex.set(g.index, g);
  if (grading && session.homework.groupWork && row.kind === "group") for (const g of job!.grades) byIndex.set(g.index, g);
  const grades = [...byIndex.values()].sort((a, b) => a.index - b.index);
  return { row, record, job, grading, grades };
}

export function scoreOf(session: HomeworkSession, grades: Grade[], adjustment = 0) {
  const raw = grades.reduce((n, g) => n + g.score, 0);
  const possible = session.homework.questions.reduce((n, q) => n + q.totalPoints, 0);
  const base = possible > 0 ? Math.round((raw / possible) * session.homework.totalPoints * 100) / 100 : 0;
  const final = Math.max(0, Math.round((base + adjustment) * 100) / 100);
  return { raw, possible, final };
}
