-- Finds the row of a visit that reports again. Not unique: old data may have two rows for one visit.
CREATE INDEX CONCURRENTLY IF NOT EXISTS pwb_eng_unit_session_idx ON public.pwb_pwbunitengagement (pwb_unit_id, session_id) WHERE session_id <> '';
