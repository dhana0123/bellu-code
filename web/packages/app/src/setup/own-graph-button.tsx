import { Button } from "@bellucode/ui";
import { useNavigate } from "@solidjs/router";

export const OWN_GRAPH_LABEL = "Host your own graph";
export const KNOWLEDGE_GRAPH_SETTINGS = "/settings/knowledge-graph";

/** Small button in the Basic strip under the Home composer; opens the Security knowledge graph settings. */
export function OwnGraphButton() {
  const navigate = useNavigate();
  return (
    <Button variant="ghost" size="sm" title="Host your own security knowledge graph" onClick={() => navigate(KNOWLEDGE_GRAPH_SETTINGS)}>
      {OWN_GRAPH_LABEL}
    </Button>
  );
}
