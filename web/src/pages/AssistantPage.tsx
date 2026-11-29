import { useSearchParams } from "react-router-dom";
import { Page } from "../components/AppShell";
import { AssistantChat } from "../components/AssistantChat";

export function AssistantPage() {
  const [params, setParams] = useSearchParams();
  const clearContext = () => {
    const next = new URLSearchParams(params);
    next.delete("context");
    setParams(next, { replace: true });
  };
  return (
    <Page full>
      <AssistantChat historyKey="grader.assistant" context={params.get("context") ?? ""} onClearContext={clearContext} />
    </Page>
  );
}
