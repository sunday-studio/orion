import { useState } from "react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Select,
} from "@/design-system";
import { FAIL_AFTER, INTERVALS } from "../node-timing";

/** What a bulk change does to the incident and alert switches; "keep" leaves them as they are. */
export type BulkAlerting = { auto_incident: boolean; auto_alert: boolean };

const ALERTING_CHOICES: Record<string, BulkAlerting | undefined> = {
  keep: undefined,
  both: { auto_incident: true, auto_alert: true },
  incident: { auto_incident: true, auto_alert: false },
  none: { auto_incident: false, auto_alert: false },
};

/** Picks a check frequency for the selected Node monitors. */
export const MonitorIntervalDialog = ({
  open,
  count,
  pending,
  onOpenChange,
  onApply,
}: {
  open: boolean;
  count: number;
  pending: boolean;
  onOpenChange: (open: boolean) => void;
  onApply: (interval: number, failAfter?: number, alerting?: BulkAlerting) => void;
}) => {
  const [interval, setInterval] = useState("60");
  const [failAfter, setFailAfter] = useState("keep");
  const [alerting, setAlerting] = useState("keep");
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-[440px] gap-3.5 rounded-2xl p-5">
        <DialogHeader>
          <DialogTitle className="text-[16px]">
            Change how often {count} {count === 1 ? "monitor runs" : "monitors run"}
          </DialogTitle>
          <DialogDescription>
            Applies to monitors that run on a server through its Node and are managed by Orion. The
            Node picks it up at its next sync, about a minute.
          </DialogDescription>
        </DialogHeader>
        <label className="grid gap-1.5 text-[12.5px] font-medium">
          Check
          <Select
            aria-label="Check frequency"
            className="w-full"
            options={INTERVALS}
            value={interval}
            onValueChange={setInterval}
          />
        </label>
        <label className="grid gap-1.5 text-[12.5px] font-medium">
          Down after
          <Select
            aria-label="Failed checks before down"
            className="w-full"
            options={[{ value: "keep", label: "Keep as is" }, ...FAIL_AFTER]}
            value={failAfter}
            onValueChange={setFailAfter}
          />
        </label>
        <label className="grid gap-1.5 text-[12.5px] font-medium">
          Incidents and alerts
          <Select
            aria-label="Incidents and alerts"
            className="w-full"
            options={[
              { value: "keep", label: "Keep as is" },
              { value: "both", label: "Create incidents and send alerts" },
              { value: "incident", label: "Create incidents, no alerts" },
              { value: "none", label: "No incidents, no alerts" },
            ]}
            value={alerting}
            onValueChange={setAlerting}
          />
        </label>
        <DialogFooter>
          <Button variant="secondary" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            disabled={pending}
            onClick={() =>
              onApply(
                Number(interval),
                failAfter === "keep" ? undefined : Number(failAfter),
                ALERTING_CHOICES[alerting],
              )
            }
          >
            {pending ? "Applying..." : "Apply"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
