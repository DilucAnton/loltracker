ALTER TABLE players
ADD COLUMN IF NOT EXISTS slug TEXT;

UPDATE players
SET slug = LOWER(
    REGEXP_REPLACE(
        REGEXP_REPLACE(
            COALESCE(game_name, '') || '-' || COALESCE(tag_line, ''),
            '[^[:alnum:][:alpha:]]+',
            '-',
            'g'
        ),
        '-+',
        '-',
        'g'
    )
)
WHERE slug IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_players_slug_unique
ON players(slug)
WHERE slug IS NOT NULL AND slug <> '';