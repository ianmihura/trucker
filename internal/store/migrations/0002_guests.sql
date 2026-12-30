-- A guest is a session with a name and no user.
ALTER TABLE sessions
    ALTER COLUMN user_id DROP NOT NULL,
    ADD COLUMN guest_name text,
    ADD CONSTRAINT sessions_user_or_guest CHECK ((user_id IS NULL) <> (guest_name IS NULL));
