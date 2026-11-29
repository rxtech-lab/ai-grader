import { useCallback, useEffect, useState } from "react";
import { Skeleton } from "@mui/material";
import { api, errorText } from "../api/client";
import type { Student } from "../api/types";
import { Page, PageHeader } from "../components/AppShell";
import { StudentTable } from "../components/StudentTable";
import { useFeedback } from "../components/Feedback";

export function StudentsPage() {
  const feedback = useFeedback();
  const [students, setStudents] = useState<Student[] | null>(null);
  const load = useCallback(() => {
    api.students().then(setStudents).catch((err) => feedback.toast(errorText(err), "error"));
  }, [feedback]);
  useEffect(load, [load]);
  return (
    <Page>
      <PageHeader title="Students" subtitle="Every student across your classes. Open a student to see their grade history." />
      {students ? <StudentTable students={students} onChanged={load} /> : <Skeleton variant="rounded" height={420} />}
    </Page>
  );
}
