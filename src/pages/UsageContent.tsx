import { Text, useInput } from "ink";
import { useAppContext } from "../hooks/use-app-context";
import { useUsageContext } from "../hooks/use-usage-context";
import { HomeworkSelectView } from "../components/usage/homework-select-view";
import { StudentUsageView } from "../components/usage/student-usage-view";

export function UsageContent() {
  const { dbRef, isDbReady } = useAppContext();
  const { state, goBack } = useUsageContext();

  // Global ESC handler for navigation
  useInput(
    (_input, key) => {
      if (key.escape && state !== "select_homework") {
        goBack();
      }
    },
    { isActive: state !== "select_homework" }
  );

  if (!isDbReady || !dbRef.current) {
    return <Text>Loading...</Text>;
  }

  switch (state) {
    case "select_homework":
      return <HomeworkSelectView />;
    case "student_usage":
      return <StudentUsageView />;
    default:
      return <Text color="red">Invalid state: {state}</Text>;
  }
}
