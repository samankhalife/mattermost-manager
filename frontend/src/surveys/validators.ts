export const surveyVariables = [
  "agent_name",
  "customer_name",
  "team_name",
  "channel_name",
  "closed_at",
  "conversation_id",
] as const;
export function unknownVariables(text: string) {
  const found = [...text.matchAll(/{{\s*([^}]+)\s*}}/g)].map((m) =>
    m[1].trim(),
  );
  return found.filter(
    (v) => !surveyVariables.includes(v as (typeof surveyVariables)[number]),
  );
}
export function validateTemplate(value: {
  name: string;
  message: string;
  option_labels: string[];
}) {
  const errors: Record<string, string> = {};
  if (!value.name.trim()) errors.name = "Name is required";
  if (!value.message.trim()) errors.message = "Question is required";
  if (
    value.option_labels.length !== 5 ||
    value.option_labels.some((v) => !v.trim())
  )
    errors.option_labels = "All five score labels are required";
  const unknown = unknownVariables(
    [value.message, ...value.option_labels].join(" "),
  );
  if (unknown.length)
    errors.variables = `Unknown variables: ${unknown.join(", ")}`;
  return errors;
}
export function campaignActions(status: string) {
  return {
    canEdit: ["draft", "ready"].includes(status),
    canLaunch: ["ready", "draft"].includes(status),
    canPause: ["queued", "sending"].includes(status),
    canResume: status === "paused",
    canCancel: ["scheduled", "queued", "sending", "paused"].includes(status),
    canRetry: status === "completed_with_errors",
  };
}
