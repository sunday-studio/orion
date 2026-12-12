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
  const [replyTo, setReplyTo] = useState("");
  const [testTo, setTestTo] = useState("");
  const [testError, setTestError] = useState("");

  useEffect(() => {
    if (!data) return;
    setFrom(data.from ?? "");
    setReplyTo(data.reply_to ?? "");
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
  const keyFromEnvironment = data?.key_source === "environment";
  const fromFromEnvironment = data?.from_source === "environment";
  const dirty =
    key.trim() !== "" ||
    (!fromFromEnvironment && from.trim() !== (data?.from ?? "")) ||
    replyTo.trim() !== (data?.reply_to ?? "");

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
            keyFromEnvironment
              ? "Set by ORION_RESEND_API_KEY on the Core host. Remove that variable to manage the key here."
              : data?.key_configured
                ? `Saved as ${data.key_mask}. Paste a new key to replace it.`
                : "Create a key in the Resend dashboard (sending access is enough)."
          }
        >
          <Input
            type="password"
            autoComplete="off"
            placeholder={data?.key_configured ? (data.key_mask ?? "") : "re_..."}
            disabled={keyFromEnvironment}
            value={key}
            onChange={(e) => setKey(e.target.value)}
          />
        </Labeled>
        <Labeled
          label="Sender"
          hint={
            fromFromEnvironment
              ? "Set by ORION_EMAIL_FROM on the Core host."
              : data?.from_domain
                ? `The domain ${data.from_domain} must be verified in Resend.`
                : "For example Orion <alerts@example.com>. The domain must be verified in Resend."
          }
        >
          <Input
            placeholder="Orion <alerts@example.com>"
            disabled={fromFromEnvironment}
            value={from}
            onChange={(e) => setFrom(e.target.value)}
          />
        </Labeled>
        <Labeled label="Reply-to (optional)">
          <Input value={replyTo} onChange={(e) => setReplyTo(e.target.value)} />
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
                ...(fromFromEnvironment ? {} : { from: from.trim() }),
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
