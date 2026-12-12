import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";
import { Button, FieldPanel, Input, Select, StatusBadge, Switch, useToast } from "@/design-system";
import { Labeled } from "@/features/settings/components-ui";
import {
  getGetLogSilenceAlertQueryKey,
  useGetLogSilenceAlert,
  useSetLogSilenceAlert,
} from "@/orion-sdk";
import {
  CUSTOM_THRESHOLD,
  SILENCE_DEFAULT_SECONDS,
  SILENCE_THRESHOLDS,
  customThresholdSeconds,
  silenceStatus,
  thresholdChoice,
} from "../silence-alert-model";

export const AlertsTab = ({ appId }: { appId: string }) => {
  const toast = useToast();
  const queryClient = useQueryClient();
  const query = useGetLogSilenceAlert(appId, {
    query: { refetchInterval: 30_000 },
  });
  const alert = query.data;
  const saved = alert?.threshold_seconds ?? SILENCE_DEFAULT_SECONDS;
  const [choice, setChoice] = useState<string | null>(null);
  const [minutes, setMinutes] = useState<string | null>(null);
  const shown = choice ?? thresholdChoice(saved);
  const customMinutes = minutes ?? String(Math.round(saved / 60));
  const pending =
    shown === CUSTOM_THRESHOLD ? customThresholdSeconds(customMinutes) : Number(shown);

  const save = useSetLogSilenceAlert({
    mutation: {
      onSuccess: (next) => {
        queryClient.setQueryData(getGetLogSilenceAlertQueryKey(appId), next);
        setChoice(null);
        setMinutes(null);
        toast.add({
          title: next.enabled ? "Silence alert saved" : "Silence alert turned off",
        });
      },
      onError: (failure) => toast.add({ title: (failure as Error).message || "Unable to save" }),
    },
  });

  if (query.isError) {
    return <p className="text-[13px] text-quiet">Unable to load the silence alert.</p>;
  }
  if (!alert) return null;
  const status = silenceStatus(alert);
  const changed = pending !== null && pending !== saved;

  return (
    <div className="flex flex-col gap-3.5">
      <FieldPanel title="Silence alert" aside="Opt in: alert when this app stops sending logs">
        <div className="flex items-center justify-between gap-4">
          <div className="flex items-center gap-2 text-[13.5px]">
            <StatusBadge status={status.tone}>
              {alert.enabled ? (alert.state === "firing" ? "Firing" : "Active") : "Off"}
            </StatusBadge>
            <span className="text-quiet">{status.text}</span>
          </div>
          <Switch
            aria-label="Silence alert"
            checked={alert.enabled ?? false}
            disabled={save.isPending}
            onCheckedChange={(next) =>
              save.mutate({
                id: appId,
                data: { enabled: next, threshold_seconds: pending ?? saved },
              })
            }
          />
        </div>
        {alert.incident_id ? (
          <p className="mt-2 text-[13px]">
            <Link className="underline" to={`/incidents/${alert.incident_id}`}>
              Open the incident
            </Link>
          </p>
        ) : null}
        <div className="mt-3 grid grid-cols-2 gap-4">
          <Labeled
            label="Alert after"
            hint="Between 5 minutes and 7 days. Quiet apps should use a longer threshold."
          >
            <Select
              aria-label="Alert after"
              className="w-full"
              options={SILENCE_THRESHOLDS}
              value={shown}
              onValueChange={setChoice}
            />
          </Labeled>
          {shown === CUSTOM_THRESHOLD ? (
            <Labeled
              label="Custom threshold, minutes"
              error={pending === null ? "Enter 5 to 10080 minutes" : undefined}
            >
              <Input
                inputMode="numeric"
                value={customMinutes}
                onChange={(event) => setMinutes(event.target.value.replace(/\D/g, ""))}
              />
            </Labeled>
          ) : null}
        </div>
        <p className="mt-3 text-xs text-quiet">
          Turning it on gives one full threshold before it can fire. An app that has never sent a
          log fires one threshold after you turn it on. It recovers on its own when logs resume.
        </p>
      </FieldPanel>
      <div className="flex justify-end">
        <Button
          disabled={save.isPending || !alert.enabled || !changed}
          onClick={() =>
            pending !== null &&
            save.mutate({
              id: appId,
              data: { enabled: true, threshold_seconds: pending },
            })
          }
        >
          Save threshold
        </Button>
      </div>
    </div>
  );
};
