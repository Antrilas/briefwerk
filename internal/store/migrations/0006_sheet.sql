-- Phase 10: Briefart im Archiv ('' = Brief, 'sheet' = Adressblatt).
ALTER TABLE archive ADD COLUMN kind TEXT NOT NULL DEFAULT '';
