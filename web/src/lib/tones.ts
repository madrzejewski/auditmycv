// Semantic tones of the charter: a text colour, its tinted background and the
// pictogram that goes with it, so a state is never conveyed by colour alone.
import type { IconName } from "./icons";

export type Tone = "success" | "warning" | "error" | "info";

export const tones: Record<Tone, { text: string; bg: string; icon: IconName }> = {
  success: { text: "text-success", bg: "bg-success-bg", icon: "check" },
  warning: { text: "text-warning", bg: "bg-warning-bg", icon: "order" },
  error: { text: "text-error", bg: "bg-error-bg", icon: "warning" },
  info: { text: "text-info", bg: "bg-info-bg", icon: "info" },
};
