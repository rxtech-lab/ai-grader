import { useInput, Text } from "ink";
import { useAppContext } from "../hooks/use-app-context";
import { useViewContext } from "../hooks/use-view-context";
import { HomeworkSelectView } from "../components/view/homework-select-view";
import { StudentListView } from "../components/view/student-list-view";
import { StudentDetailView } from "../components/view/student-detail-view";
import { QuestionDetailView } from "../components/view/question-detail-view";

export function ViewContent() {
  const { dbRef, isDbReady } = useAppContext();
  const { state, goBack } = useViewContext();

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
    case "student_list":
      return <StudentListView />;
    case "student_detail":
      return <StudentDetailView />;
    case "question_detail":
    case "edit_score":
    case "confirm_edit":
      return <QuestionDetailView />;
    default:
      return <Text>Invalid state</Text>;
  }
}
