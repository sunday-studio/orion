import { Link } from "react-router-dom";
import { Callout } from "@/design-system";
import { useGetOverview } from "@/orion-sdk";

/** Shown while monitors are set to send alerts but no alert channel is enabled. */
export const NoAlertChannelBanner = ({ className }: { className?: string }) => {
  const overview = useGetOverview();
  if (overview.data?.no_alert_channel !== true) return null;
  return (
    <Callout tone="warn" className={className}>
      No alert channel yet: alerts are being suppressed, so nobody is told when a monitor fails.{" "}
      <Link className="underline" to="/alerts/channels">
        Add a channel
      </Link>
    </Callout>
  );
};
