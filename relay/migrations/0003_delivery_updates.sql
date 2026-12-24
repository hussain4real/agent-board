CREATE TRIGGER delivered AFTER UPDATE OF state ON deliveries WHEN OLD.state<>NEW.state BEGIN
    INSERT INTO changes(message_id) VALUES(NEW.parent_id);
END;
CREATE INDEX changes_by_message ON changes(message_id, seq);
