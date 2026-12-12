-- At most one silence rule per app. "silence" rules fire when an app sends no logs for window_seconds
-- (5 minutes to 7 days); they reuse log_alert_rules, so no column is added.
CREATE UNIQUE INDEX IF NOT EXISTS idx_log_alert_rules_one_silence_per_app ON log_alert_rules(app_id) WHERE mode = 'silence';
