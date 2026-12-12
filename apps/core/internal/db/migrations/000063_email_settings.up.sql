-- Email through Resend: sender, reply-to, the encrypted Resend API key, and a generated secret that encrypts it.
ALTER TABLE instance_settings ADD COLUMN email_from TEXT NOT NULL DEFAULT '';
ALTER TABLE instance_settings ADD COLUMN email_reply_to TEXT NOT NULL DEFAULT '';
ALTER TABLE instance_settings ADD COLUMN email_resend_key_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE instance_settings ADD COLUMN email_secret TEXT NOT NULL DEFAULT '';
