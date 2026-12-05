export const roleColorPresets = [
  { label: "Development", value: "#3B82F6" },
  { label: "Tier 1", value: "#10B981" },
  { label: "Tier 2", value: "#F59E0B" },
  { label: "Team Lead", value: "#EF4444" },
  { label: "QC", value: "#06B6D4" },
  { label: "Admin / Default", value: "#6B7280" },
] as const;

export const defaultRoleColor: string = roleColorPresets[0].value;
