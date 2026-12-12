import { Link } from "react-router-dom";
import { Switch } from "@/design-system";
import { useGetOverview } from "@/orion-sdk";
import type { AlertingValue } from "./alerting-model";
import { nextAlerting } from "./alerting-model";

const Row = ({
  label,
  hint,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  hint: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (next: boolean) => void;
}) => (
  <div className="flex items-start justify-between gap-4">
    <div className="grid gap-0.5 text-[13px]">
      <span className="font-medium">{label}</span>
      <span className="text-xs text-faint">{hint}</span>
    </div>
    <Switch
      aria-label={label}
      checked={checked}
      disabled={disabled}
      onCheckedChange={(next) => onChange(Boolean(next))}
    />
  </div>
);

/** The two switches of a monitor: open an incident when it fails, and send an alert for it. */
export const AlertingSwitches = ({
  value,
  onChange,
  disabled,
  subject = "monitor",
}: {
  value: AlertingValue;
  onChange: (next: AlertingValue) => void;
  disabled?: boolean;
  subject?: string;
}) => {
  const overview = useGetOverview();
  const noChannel = overview.data?.no_alert_channel === true;
  return (
    <div className="grid gap-3">
      <Row
        label="Create an incident"
        hint={`Open an incident when this ${subject} fails. Off keeps the health red but opens nothing.`}
        checked={value.autoIncident}
        disabled={disabled}
        onChange={(autoIncident) => onChange(nextAlerting(value, { autoIncident }))}
      />
      <Row
        label="Send an alert"
        hint={
          value.autoIncident
            ? "Message your alert channels when the incident opens and when it recovers."
            : "Turn on incidents first. An alert is about an incident."
        }
        checked={value.autoAlert}
        disabled={disabled || !value.autoIncident}
        onChange={(autoAlert) => onChange(nextAlerting(value, { autoAlert }))}
      />
      {noChannel && value.autoAlert && (
        <p className="text-xs text-faint">
          No alert channel is set up yet, so alerts are suppressed.{" "}
          <Link className="underline" to="/alerts/channels">
            Add a channel
          </Link>
        </p>
      )}
    </div>
  );
};
