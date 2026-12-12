export type AlertingValue = { autoIncident: boolean; autoAlert: boolean };

export const DEFAULT_ALERTING: AlertingValue = { autoIncident: true, autoAlert: true };

/** Turning the incident off turns the alert off too; an alert needs an incident. */
export const nextAlerting = (
  current: AlertingValue,
  change: Partial<AlertingValue>,
): AlertingValue => {
  const autoIncident = change.autoIncident ?? current.autoIncident;
  const autoAlert = autoIncident ? (change.autoAlert ?? current.autoAlert) : false;
  return { autoIncident, autoAlert };
};
