import { describe, it, expect, beforeEach, afterEach, mock } from "bun:test";
import { render, cleanup } from "ink-testing-library";
import React, { useEffect } from "react";
import { ViewProvider, type ViewState } from "../../context/view-context";
import { AppContext, type AppContextValue } from "../../context/app-context";
import { StudentListView } from "./student-list-view";
import { useViewContext } from "../../hooks/use-view-context";
import type { Homework } from "../../schema";
import type { DB } from "../../db";

// Strip ANSI escape codes from string for testing
const stripAnsi = (str: string) => str.replace(/\x1B\[[0-9;]*[a-zA-Z]/g, "");

// Mock homework for testing
const mockHomework: Homework = {
  id: "test-hw-1",
  title: "Test Homework",
  description: "A test homework",
  totalPoints: 100,
  questions: [
    { title: "Question 1", description: "First question", totalPoints: 50 },
    { title: "Question 2", description: "Second question", totalPoints: 50 },
  ],
};

// Mock student data
const mockStudentsWithGrades = [
  {
    student: { studentId: "student-1", name: "Alice" },
    grades: [
      { score: 45, possibleScore: 50, gradedAt: new Date() },
      { score: 40, possibleScore: 50, gradedAt: new Date() },
    ],
  },
  {
    student: { studentId: "student-2", name: "Bob" },
    grades: [
      { score: 30, possibleScore: 50, gradedAt: new Date() },
      { score: 35, possibleScore: 50, gradedAt: new Date() },
    ],
  },
  {
    student: { studentId: "student-3", name: "Charlie" },
    grades: [
      { score: 48, possibleScore: 50, gradedAt: new Date() },
      { score: 47, possibleScore: 50, gradedAt: new Date() },
    ],
  },
];

// Mock the searchStudentsWithGrades function
mock.module("../../db/queries", () => ({
  searchStudentsWithGrades: async () => mockStudentsWithGrades,
}));

// Create a mock AppContext value
function createMockAppContext(): AppContextValue {
  const mockDb = {} as DB;
  return {
    sandboxRef: { current: null },
    dbRef: { current: mockDb },
    isGradingRef: { current: false },
    abortControllerRef: { current: null },
    currentMode: "view",
    setCurrentMode: () => {},
    initializeApp: async () => {},
    cleanupApp: () => {},
    isDbReady: true,
  };
}

/**
 * Wait for a specific text to appear in the last frame
 */
async function waitForText(
  instance: ReturnType<typeof render>,
  text: string,
  timeout = 5000
): Promise<void> {
  const start = Date.now();
  while (Date.now() - start < timeout) {
    const frame = instance.lastFrame();
    if (frame && stripAnsi(frame).includes(text)) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(
    `Timeout waiting for text: "${text}". Last frame: ${stripAnsi(
      instance.lastFrame() || ""
    )}`
  );
}

// Test wrapper that provides both contexts
function TestWrapper({
  children,
  initialState = "student_list",
  initialHomework = mockHomework,
}: {
  children: React.ReactNode;
  initialState?: ViewState;
  initialHomework?: Homework;
}) {
  const mockAppContext = createMockAppContext();
  return (
    <AppContext.Provider value={mockAppContext}>
      <ViewProvider initialState={initialState} initialHomework={initialHomework}>
        {children}
      </ViewProvider>
    </AppContext.Provider>
  );
}

// Component that reads and displays context state for testing
function ContextStateReader({
  onStateRead,
}: {
  onStateRead: (state: {
    studentListIndex: number;
    studentListScrollOffset: number;
    viewState: ViewState;
  }) => void;
}) {
  const { studentListIndex, studentListScrollOffset, state } = useViewContext();
  useEffect(() => {
    onStateRead({
      studentListIndex,
      studentListScrollOffset,
      viewState: state,
    });
  }, [studentListIndex, studentListScrollOffset, state, onStateRead]);
  return null;
}

// Component that can modify context state for testing
function ContextStateModifier({
  targetIndex,
  targetState,
  triggerGoBack,
}: {
  targetIndex?: number;
  targetState?: ViewState;
  triggerGoBack?: boolean;
}) {
  const { setStudentListIndex, setState, goBack } = useViewContext();
  useEffect(() => {
    if (targetIndex !== undefined) {
      setStudentListIndex(targetIndex);
    }
    if (targetState !== undefined) {
      setState(targetState);
    }
  }, [targetIndex, targetState, setStudentListIndex, setState]);

  useEffect(() => {
    if (triggerGoBack) {
      goBack();
    }
  }, [triggerGoBack, goBack]);

  return null;
}

describe("StudentListView Selection Persistence", () => {
  afterEach(() => {
    cleanup();
  });

  it("should preserve selected index when navigating to detail and back", async () => {
    let contextState = {
      studentListIndex: 0,
      studentListScrollOffset: 0,
      viewState: "student_list" as ViewState,
    };

    const mockAppContext = createMockAppContext();

    // First, render and select a student
    const instance = render(
      <AppContext.Provider value={mockAppContext}>
        <ViewProvider initialState="student_list" initialHomework={mockHomework}>
          <StudentListView />
          <ContextStateReader onStateRead={(s) => (contextState = s)} />
        </ViewProvider>
      </AppContext.Provider>
    );

    // Wait for students to load
    await waitForText(instance, "Alice");

    // Navigate down twice to select the third student (Charlie)
    instance.stdin.write("\u001B[B"); // Down arrow
    await new Promise((resolve) => setTimeout(resolve, 100));
    instance.stdin.write("\u001B[B"); // Down arrow
    await new Promise((resolve) => setTimeout(resolve, 100));

    // Verify index changed
    expect(contextState.studentListIndex).toBe(2);

    // Press enter to go to student detail (this changes state to student_detail)
    instance.stdin.write("\r");
    await new Promise((resolve) => setTimeout(resolve, 100));

    // Verify state changed but index is preserved
    expect(contextState.viewState).toBe("student_detail");
    expect(contextState.studentListIndex).toBe(2);

    instance.unmount();
  });

  it("should render with correct selection from context", async () => {
    const mockAppContext = createMockAppContext();

    // Render with a pre-set index
    const instance = render(
      <AppContext.Provider value={mockAppContext}>
        <ViewProvider initialState="student_list" initialHomework={mockHomework}>
          <ContextStateModifier targetIndex={1} />
          <StudentListView />
        </ViewProvider>
      </AppContext.Provider>
    );

    // Wait for students to load
    await waitForText(instance, "Bob");
    await new Promise((resolve) => setTimeout(resolve, 200));

    // The second student (Bob) should be selected (indicated by ">")
    const frame = stripAnsi(instance.lastFrame() || "");
    const lines = frame.split("\n");

    // Find the line with Bob and check if it has the selection indicator
    const bobLine = lines.find((line) => line.includes("Bob"));
    expect(bobLine).toBeDefined();
    expect(bobLine).toContain(">");

    instance.unmount();
  });

  it("should clamp index when it exceeds student list length", async () => {
    let contextState = {
      studentListIndex: 0,
      studentListScrollOffset: 0,
      viewState: "student_list" as ViewState,
    };

    const mockAppContext = createMockAppContext();

    // Set initial index to 10 which exceeds the 3 students we have
    const instance = render(
      <AppContext.Provider value={mockAppContext}>
        <ViewProvider initialState="student_list" initialHomework={mockHomework}>
          <ContextStateModifier targetIndex={10} />
          <StudentListView />
          <ContextStateReader onStateRead={(s) => (contextState = s)} />
        </ViewProvider>
      </AppContext.Provider>
    );

    // Wait for students to load and clamping to happen
    await waitForText(instance, "Alice");
    await new Promise((resolve) => setTimeout(resolve, 200));

    // Index should be clamped to 2 (last valid index for 3 students)
    expect(contextState.studentListIndex).toBe(2);

    instance.unmount();
  });

  it("should reset index and scroll when going back from student_list via goBack", async () => {
    let contextState = {
      studentListIndex: 0,
      studentListScrollOffset: 0,
      viewState: "student_list" as ViewState,
    };
    let triggerGoBack = false;

    const mockAppContext = createMockAppContext();

    // Helper component that can trigger goBack
    function GoBackTrigger({ trigger }: { trigger: boolean }) {
      const { goBack } = useViewContext();
      useEffect(() => {
        if (trigger) {
          goBack();
        }
      }, [trigger, goBack]);
      return null;
    }

    const instance = render(
      <AppContext.Provider value={mockAppContext}>
        <ViewProvider initialState="student_list" initialHomework={mockHomework}>
          <StudentListView />
          <ContextStateReader onStateRead={(s) => (contextState = s)} />
          <GoBackTrigger trigger={triggerGoBack} />
        </ViewProvider>
      </AppContext.Provider>
    );

    // Wait for students to load
    await waitForText(instance, "Alice");

    // Navigate down to select a different student
    instance.stdin.write("\u001B[B"); // Down arrow
    await new Promise((resolve) => setTimeout(resolve, 100));

    expect(contextState.studentListIndex).toBe(1);

    instance.unmount();

    // Render again with goBack triggered
    triggerGoBack = true;
    const instance2 = render(
      <AppContext.Provider value={mockAppContext}>
        <ViewProvider initialState="student_list" initialHomework={mockHomework}>
          <ContextStateModifier targetIndex={1} />
          <ContextStateReader onStateRead={(s) => (contextState = s)} />
          <GoBackTrigger trigger={triggerGoBack} />
        </ViewProvider>
      </AppContext.Provider>
    );

    await new Promise((resolve) => setTimeout(resolve, 200));

    // Index should be reset to 0 when going back from student_list
    expect(contextState.studentListIndex).toBe(0);
    expect(contextState.viewState).toBe("select_homework");

    instance2.unmount();
  });
});
