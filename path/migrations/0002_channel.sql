-- The channel of a group that the path is the plan of, or 0. A plan has the author 0, because it belongs to the group.
ALTER TABLE path_path ADD COLUMN channel {{int}} NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX path_path_channel ON path_path (channel) WHERE channel > 0;
