-- Sender name saved in Settings, Email (overrides ORION_EMAIL_FROM_NAME).
ALTER TABLE instance_settings ADD COLUMN email_from_name TEXT NOT NULL DEFAULT '';
