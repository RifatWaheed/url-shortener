DROP INDEX idx_clicks_link_id;

CREATE INDEX idx_clicks_link_id_clicked_at ON clicks (link_id, clicked_at);

ALTER TABLE clicks DROP COLUMN country;
