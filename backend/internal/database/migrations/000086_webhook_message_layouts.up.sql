-- Per-hook, per-event chat message layouts (#697). '{}' is "every event as the
-- format's default": every existing hook keeps sending today's messages byte for
-- byte, with no data migration. The shape inside is notification.MessageLayouts,
-- written only through authstore. The CHECK refuses anything that is not an
-- object, so a stray scalar never reaches the decoder.
ALTER TABLE webhook_configs
    ADD COLUMN message_layouts jsonb NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(message_layouts) = 'object');
