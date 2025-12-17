import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { getStudentGrades, updateGrade } from "../db/queries";
import { useAppContext } from "./use-app-context";

export function useStudentGrades(
  studentId: string | null,
  homeworkId: string | null
) {
  const { dbRef } = useAppContext();

  return useQuery({
    queryKey: ["studentGrades", studentId, homeworkId],
    queryFn: async () => {
      if (!dbRef.current || !studentId || !homeworkId) {
        return [];
      }
      return await getStudentGrades(dbRef.current, studentId, homeworkId);
    },
    enabled: !!dbRef.current && !!studentId && !!homeworkId,
  });
}

export function useUpdateGrade() {
  const { dbRef } = useAppContext();
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({
      studentId,
      questionIndex,
      homeworkId,
      score,
      feedback,
    }: {
      studentId: string;
      questionIndex: number;
      homeworkId: string;
      score: number;
      feedback: string;
    }) => {
      if (!dbRef.current) {
        throw new Error("Database not initialized");
      }
      return updateGrade(
        dbRef.current,
        studentId,
        questionIndex,
        homeworkId,
        score,
        feedback
      );
    },
    onSuccess: (_, variables) => {
      // Invalidate the query to refetch fresh data
      queryClient.invalidateQueries({
        queryKey: ["studentGrades", variables.studentId, variables.homeworkId],
      });
    },
  });
}
