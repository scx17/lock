PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS administrator (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    username TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS source_questions (
    id INTEGER PRIMARY KEY,
    primary_provider_id INTEGER NOT NULL,
    subject_id INTEGER NOT NULL,
    grade INTEGER NOT NULL,
    semester TEXT NOT NULL DEFAULT '',
    source_type TEXT NOT NULL,
    prompt TEXT NOT NULL,
    options_json TEXT NOT NULL,
    answer_text TEXT NOT NULL,
    reference_text TEXT NOT NULL,
    fingerprint TEXT NOT NULL UNIQUE,
    structure_status TEXT NOT NULL,
    review_reasons_json TEXT NOT NULL,
    raw_json TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS source_identities (
    provider TEXT NOT NULL,
    provider_id INTEGER NOT NULL,
    source_id INTEGER NOT NULL REFERENCES source_questions(id),
    raw_json TEXT NOT NULL,
    first_seen_at TEXT NOT NULL,
    PRIMARY KEY(provider, provider_id)
);
CREATE INDEX IF NOT EXISTS source_identity_source ON source_identities(source_id);
CREATE TABLE IF NOT EXISTS source_conflicts (
    id INTEGER PRIMARY KEY,
    source_id INTEGER NOT NULL REFERENCES source_questions(id),
    provider_id INTEGER NOT NULL,
    reason TEXT NOT NULL,
    incoming_hash TEXT NOT NULL,
    raw_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE(source_id, provider_id, incoming_hash)
);
CREATE TABLE IF NOT EXISTS import_batches (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    record_count INTEGER NOT NULL,
    source_count INTEGER NOT NULL,
    id_duplicates INTEGER NOT NULL,
    content_duplicates INTEGER NOT NULL,
    conflicts INTEGER NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS textbooks (
    id INTEGER PRIMARY KEY,
    grade INTEGER NOT NULL CHECK(grade BETWEEN 2 AND 6),
    subject_id INTEGER NOT NULL,
    semester TEXT NOT NULL CHECK(semester IN ('upper','lower')),
    edition TEXT NOT NULL,
    provider_edition_id INTEGER NOT NULL DEFAULT 0,
    verified INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 1,
    UNIQUE(grade, subject_id, semester, edition)
);
CREATE TABLE IF NOT EXISTS lessons (
    id INTEGER PRIMARY KEY,
    textbook_id INTEGER NOT NULL REFERENCES textbooks(id),
    provider_chapter_id INTEGER NOT NULL DEFAULT 0,
    provider_parent_id INTEGER NOT NULL DEFAULT 0,
    name TEXT NOT NULL,
    position INTEGER NOT NULL,
    is_course INTEGER NOT NULL DEFAULT 0,
    verified INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS lesson_provider_identity
    ON lessons(textbook_id, provider_chapter_id) WHERE provider_chapter_id > 0;
CREATE INDEX IF NOT EXISTS lesson_order ON lessons(textbook_id, position, id);
CREATE TABLE IF NOT EXISTS curriculum_quota (
    id INTEGER PRIMARY KEY CHECK(id=1),
    baseline INTEGER NOT NULL DEFAULT 10 CHECK(baseline>0),
    lesson_cap INTEGER NOT NULL DEFAULT 50 CHECK(lesson_cap>=baseline),
    book_cap INTEGER NOT NULL DEFAULT 1500 CHECK(book_cap>=lesson_cap)
);
INSERT OR IGNORE INTO curriculum_quota(id) VALUES(1);

CREATE TABLE IF NOT EXISTS questions (
    id TEXT PRIMARY KEY,
    source_id INTEGER NOT NULL REFERENCES source_questions(id),
    subject_id INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('single_choice','multiple_choice','true_false','short_text')),
    prompt TEXT NOT NULL,
    options_json TEXT NOT NULL,
    answer_json TEXT NOT NULL,
    fingerprint TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','published','withdrawn')),
    active INTEGER NOT NULL DEFAULT 0,
    reviewed INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS question_lessons (
    question_id TEXT NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    lesson_id INTEGER NOT NULL REFERENCES lessons(id),
    verified INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(question_id,lesson_id)
);
CREATE TABLE IF NOT EXISTS source_reservations (
    source_id INTEGER PRIMARY KEY REFERENCES source_questions(id),
    lesson_id INTEGER NOT NULL REFERENCES lessons(id),
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS question_state ON questions(status,active,subject_id);
