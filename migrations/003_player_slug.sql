ALTER TABLE players
ADD COLUMN IF NOT EXISTS slug TEXT;

-- normalize impossible/placeholder slugs back to NULL
UPDATE players
SET slug = NULL
WHERE slug IS NOT NULL
  AND (
    slug = ''
    OR slug = 'unknown-player'
  );

-- generate candidate slugs only for complete Riot IDs
WITH candidate_slugs AS (
    SELECT
        id,
        LOWER(
            REGEXP_REPLACE(
                REGEXP_REPLACE(
                    TRIM(COALESCE(game_name, '') || '-' || COALESCE(tag_line, '')),
                    '[^[:alnum:][:alpha:]]+',
                    '-',
                    'g'
                ),
                '-+',
                '-',
                'g'
            )
        ) AS candidate_slug
    FROM players
    WHERE game_name IS NOT NULL
      AND TRIM(game_name) <> ''
      AND game_name <> 'Unknown'
      AND tag_line IS NOT NULL
      AND TRIM(tag_line) <> ''
),
ranked_candidates AS (
    SELECT
        id,
        TRIM(BOTH '-' FROM candidate_slug) AS candidate_slug,
        ROW_NUMBER() OVER (
            PARTITION BY TRIM(BOTH '-' FROM candidate_slug)
            ORDER BY id
        ) AS rn
    FROM candidate_slugs
)
UPDATE players p
SET slug = rc.candidate_slug
FROM ranked_candidates rc
WHERE p.id = rc.id
  AND (p.slug IS NULL OR p.slug = '')
  AND rc.candidate_slug <> ''
  AND rc.rn = 1;

-- if duplicates already existed from previous runs, keep only one slug holder
WITH ranked_existing AS (
    SELECT
        id,
        ROW_NUMBER() OVER (
            PARTITION BY slug
            ORDER BY id
        ) AS rn
    FROM players
    WHERE slug IS NOT NULL
      AND slug <> ''
)
UPDATE players p
SET slug = NULL
FROM ranked_existing re
WHERE p.id = re.id
  AND re.rn > 1;

CREATE UNIQUE INDEX IF NOT EXISTS idx_players_slug_unique
ON players(slug)
WHERE slug IS NOT NULL AND slug <> '';
