export const SILENCE_MIN_SECONDS = 300;
export const SILENCE_MAX_SECONDS = 7 * 24 * 3600;
export const SILENCE_DEFAULT_SECONDS = 3600;
export const CUSTOM_THRESHOLD = "custom";

export const SILENCE_THRESHOLDS = [
  { value: "300", label: "5 minutes" },
  { value: "900", label: "15 minutes" },
  { value: "3600", label: "1 hour" },
  { value: "21600", label: "6 hours" },
  { value: "86400", label: "24 hours" },
  { value: CUSTOM_THRESHOLD, label: "Custom" },
];

/** Compact duration such as "45 s", "12 min", "2 h 5 min" or "3 d 4 h". */
export const formatSilence = (seconds: number) => {
  const total = Math.max(Math.round(seconds), 0);
  if (total < 60) return `${total} s`;
  const minutes = Math.floor(total / 60);
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return minutes % 60 ? `${hours} h ${minutes % 60} min` : `${hours} h`;
  const days = Math.floor(hours / 24);
  return hours % 24 ? `${days} d ${hours % 24} h` : `${days} d`;
};

/** The select value for a stored threshold: a preset, or "custom" for anything else. */
export const thresholdChoice = (seconds: number) =>
  SILENCE_THRESHOLDS.some((item) => item.value === String(seconds))
    ? String(seconds)
    : CUSTOM_THRESHOLD;

/** Parses a custom threshold typed as minutes; null when outside 5 minutes to 7 days. */
export const customThresholdSeconds = (minutes: string) => {
  const seconds = Math.round(Number(minutes) * 60);
  if (!Number.isFinite(seconds) || seconds < SILENCE_MIN_SECONDS || seconds > SILENCE_MAX_SECONDS) {
    return null;
  }
  return seconds;
};

export type SilenceStatus = { tone: "up" | "down" | "unknown"; text: string };

/** The one-line state shown on the card. */
export const silenceStatus = (alert: {
  enabled?: boolean;
  state?: string;
  silent_for_seconds?: number;
  last_ingest_at?: string;
}): SilenceStatus => {
  if (!alert.enabled) return { tone: "unknown", text: "Off" };
  const silent = alert.silent_for_seconds ?? 0;
  if (alert.state === "firing")
    return { tone: "down", text: `Silent for ${formatSilence(silent)}` };
  if (!alert.last_ingest_at) {
    return {
      tone: "up",
      text: "Waiting for the first log, the alert starts counting from when it was turned on",
    };
  }
  return {
    tone: "up",
    text: `Receiving logs, last ${formatSilence(silent)} ago`,
  };
};
