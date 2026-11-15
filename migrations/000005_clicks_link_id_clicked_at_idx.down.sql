ALTER TABLE clicks ADD COLUMN country TEXT;

DROP INDEX idx_clicks_link_id_clicked_at;

CREATE INDEX idx_clicks_link_id ON clicks (link_id);
