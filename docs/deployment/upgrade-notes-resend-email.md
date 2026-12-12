# Upgrade notes: Resend email

Email now goes through Resend by default, with built-in HTML and plain-text templates for alerts, alert opt-in,
status page subscriptions, incident updates and maintenance notices.

## What changes

- Add a Resend API key and a sender on a verified domain in **Settings, Email** (or set `ORION_RESEND_API_KEY` and
  `ORION_EMAIL_FROM`). One key covers alert mail and status page subscriber mail.
- Existing installs keep working with no change. If you use `ORION_ALERT_SMTP_*` or `ORION_PUBLIC_STATUS_MAIL_*`,
  those keep sending over SMTP until a Resend key is set; from then on Resend is used. Mail is now multipart
  (HTML plus text) on both transports.
- Migration `000065` adds four columns to `instance_settings` (sender, reply-to, the encrypted key and a generated
  secret). It runs on start; nothing else changes.
- The email link-signing secret no longer has to be set. When neither `ORION_ALERT_EMAIL_SECRET` nor
  `ORION_JWT_SECRET` is set, Core generates one and keeps it in its database for both the API and the Worker.
  Installs that already set one keep it, so existing links stay valid.
- A key saved in Settings is stored encrypted with a key held in the same database. That keeps it out of casual
  exposure such as log files and plain-text dumps, but anyone who can read the database file can recover it, so protect the data
  volume. A key saved in Settings overrides `ORION_RESEND_API_KEY`; clear it in Settings to fall back to the variable. The migration `000066_email_from_name` adds the saved sender name and runs on start.

## Not yet verified

The first real send needs your Resend account: choose **Send test email** after adding the key.
