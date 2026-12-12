import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Button, Callout, Input, Skeleton, StatusBadge, useToast } from "@/design-system";
import {
  getGetEmailSettingsQueryKey,
  useGetEmailSettings,
  useSendTestEmail,
  useUpdateEmailSettings,
} from "@/orion-sdk";
import { Labeled, SettingsFooter, SettingsSection } from "../components-ui";

const providerLabel = (provider?: string) =>
  provider === "resend" ? "Resend" : provider === "smtp" ? "SMTP (fallback)" : "Off";

export const EmailTab = () => {
  const toast = useToast();
  const queryClient = useQueryClient();
  const query = useGetEmailSettings();
  const data = query.data;
  const [key, setKey] = useState("");
  const [from, setFrom] = useState("");
  const [fromName, setFromName] = useState("");
  const [replyTo, setReplyTo] = useState("");
  const [testTo, setTestTo] = useState("");
  const [testError, setTestError] = useState("");

  useEffect(() => {
    if (!data) return;
    // Only values saved in Settings are editable text; env defaults show as placeholders and hints.
    setFrom(data.from_source === "settings" ? (data.from ?? "") : "");
    setFromName(data.from_name_source === "settings" ? (data.from_name ?? "") : "");
    setReplyTo(data.reply_to_source === "settings" ? (data.reply_to ?? "") : "");
  }, [data]);

  const save = useUpdateEmailSettings({
    mutation: {
      onSuccess: () => {
        setKey("");
        void queryClient.invalidateQueries({ queryKey: getGetEmailSettingsQueryKey() });
        toast.add({ title: "Email settings saved" });
      },
      onError: (failure) =>
        toast.add({ title: (failure as Error).message || "Unable to save email settings" }),
    },
  });
  const test = useSendTestEmail({
    mutation: {
      onSuccess: () => {
        setTestError("");
        toast.add({ title: "Test email sent" });
      },
      onError: (failure) => setTestError((failure as Error).message || "The test email failed."),
    },
  });

  if (query.isPending) return <Skeleton className="h-64 w-full rounded-xl" />;
  if (query.isError) return <Callout tone="down">Unable to load email settings.</Callout>;
  const saved = {
    key: data?.key_source === "settings",
    from: data?.from_source === "settings" ? (data.from ?? "") : "",
    fromName: data?.from_name_source === "settings" ? (data.from_name ?? "") : "",
    replyTo: data?.reply_to_source === "settings" ? (data.reply_to ?? "") : "",
  };
  const envKeyHint = data?.env_key_configured
    ? `Default from ORION_RESEND_API_KEY on the Core host${data.env_key_mask ? `: ${data.env_key_mask}` : ""}; saving a key here overrides it, clear it to use the environment.`
    : "";
  const envHint = (variable: string, value?: string) =>
    value
      ? `Default from ${variable} on the Core host: ${value}; saving a value here overrides it, clear it to use the environment.`
      : "";
  const dirty =
    key.trim() !== "" ||
    from.trim() !== saved.from ||
    fromName.trim() !== saved.fromName ||
    replyTo.trim() !== saved.replyTo;

  return (
    <div className="flex flex-col">
      <SettingsSection
        title="Resend"
        hint="Alerts and status page subscriber mail are sent through Resend. Orion ships the templates."
      >
        <div className="flex items-center gap-2 text-[13px]">
          Email is
          <StatusBadge status={data?.provider === "off" ? "degraded" : "up"}>
            {providerLabel(data?.provider)}
          </StatusBadge>
        </div>
        {data?.provider === "off" && (
          <Callout tone="warn">
            Email is not set up. Add a Resend API key and a sender on a verified domain to send
            alert and status page mail.
          </Callout>
        )}
        {data?.provider === "smtp" && (
          <Callout tone="warn">
            Mail is going out over the SMTP variables in the Core environment. Add a Resend key to
            switch to Resend.
          </Callout>
        )}
        <Labeled
          label="Resend API key"
          hint={
            saved.key
              ? `Saved as ${data?.key_mask}. Paste a new key to replace it. ${envKeyHint}`.trim()
              : envKeyHint || "Create a key in the Resend dashboard (sending access is enough)."
          }
        >
          <Input
            type="password"
            autoComplete="off"
            placeholder={data?.key_configured ? (data.key_mask ?? "") : "re_..."}
            value={key}
            onChange={(e) => setKey(e.target.value)}
          />
        </Labeled>
        {saved.key && (
          <div>
            <Button
              variant="secondary"
              disabled={save.isPending}
              onClick={() => save.mutate({ data: { resend_api_key: "" } })}
            >
              {data?.env_key_configured ? "Use the environment key" : "Remove saved key"}
            </Button>
          </div>
        )}
        <Labeled
          label="Sender"
          hint={
            envHint("ORION_EMAIL_FROM", data?.env_from) ||
            (data?.from_domain
              ? `The domain ${data.from_domain} must be verified in Resend.`
              : "For example Orion <alerts@example.com>. The domain must be verified in Resend.")
          }
        >
          <Input
            placeholder={data?.env_from || "Orion <alerts@example.com>"}
            value={from}
            onChange={(e) => setFrom(e.target.value)}
          />
        </Labeled>
        <Labeled
          label="Sender name (optional)"
          hint={
            envHint("ORION_EMAIL_FROM_NAME", data?.env_from_name) ||
            "Used when the sender has no name. Orion by default."
          }
        >
          <Input
            placeholder={data?.env_from_name || "Orion"}
            value={fromName}
            onChange={(e) => setFromName(e.target.value)}
          />
        </Labeled>
        <Labeled
          label="Reply-to (optional)"
          hint={envHint("ORION_EMAIL_REPLY_TO", data?.env_reply_to) || undefined}
        >
          <Input
            placeholder={data?.env_reply_to ?? ""}
            value={replyTo}
            onChange={(e) => setReplyTo(e.target.value)}
          />
        </Labeled>
      </SettingsSection>
      <SettingsSection
        title="Send a test"
        hint="Sends the built-in test email. Resend's own error is shown if it fails."
      >
        <Labeled label="Send to">
          <Input
            type="email"
            placeholder="you@example.com"
            value={testTo}
            onChange={(e) => setTestTo(e.target.value)}
          />
        </Labeled>
        {testError && <Callout tone="down">{testError}</Callout>}
        <div>
          <Button
            variant="secondary"
            disabled={test.isPending || !testTo.trim() || dirty}
            onClick={() => {
              setTestError("");
              test.mutate({ data: { to: testTo.trim() } });
            }}
          >
            Send test email
          </Button>
          {dirty && <small className="ml-3 text-xs text-quiet">Save your changes first.</small>}
        </div>
      </SettingsSection>
      <SettingsFooter>
        <Button
          disabled={save.isPending || !dirty}
          onClick={() =>
            save.mutate({
              data: {
                ...(key.trim() ? { resend_api_key: key.trim() } : {}),
                from: from.trim(),
                from_name: fromName.trim(),
                reply_to: replyTo.trim(),
              },
            })
          }
        >
          Save email settings
        </Button>
      </SettingsFooter>
    </div>
  );
};
