-- A resume is separate from the grant revision. Changing that revision would
-- break replies to valid in-flight attempts.
ALTER TABLE grants ADD COLUMN resume_seq INTEGER NOT NULL DEFAULT 0;
