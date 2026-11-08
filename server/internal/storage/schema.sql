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

CREATE TABLE IF NOT EXISTS collection_settings (
    id INTEGER PRIMARY KEY CHECK(id=1),
    enabled INTEGER NOT NULL DEFAULT 1,
    schedule TEXT NOT NULL DEFAULT '06:00',
    subjects_json TEXT NOT NULL DEFAULT '[1,2]',
    next_attempt TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT ''
);
INSERT OR IGNORE INTO collection_settings(id) VALUES(1);
CREATE TABLE IF NOT EXISTS collection_runs (
    quota_date TEXT PRIMARY KEY,
    status TEXT NOT NULL,
    used INTEGER NOT NULL DEFAULT 0,
    remaining INTEGER NOT NULL DEFAULT 0,
    member_remaining INTEGER,
    fetched INTEGER NOT NULL DEFAULT 0,
    inserted INTEGER NOT NULL DEFAULT 0,
    id_duplicates INTEGER NOT NULL DEFAULT 0,
    content_duplicates INTEGER NOT NULL DEFAULT 0,
    conflicts INTEGER NOT NULL DEFAULT 0,
    reserved INTEGER NOT NULL DEFAULT 0,
    unknown_pages INTEGER NOT NULL DEFAULT 0,
    reason TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS collection_cursors (
    scope_key TEXT PRIMARY KEY,
    offset INTEGER NOT NULL DEFAULT 0,
    exhausted_day TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS collection_requests (
    id TEXT PRIMARY KEY,
    quota_date TEXT NOT NULL REFERENCES collection_runs(quota_date),
    scope_key TEXT NOT NULL,
    group_key TEXT NOT NULL,
    scope_json TEXT NOT NULL,
    quota_before_json TEXT NOT NULL,
    page_offset INTEGER NOT NULL,
    page_limit INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending',
    returned INTEGER NOT NULL DEFAULT 0,
    inserted INTEGER NOT NULL DEFAULT 0,
    id_duplicates INTEGER NOT NULL DEFAULT 0,
    content_duplicates INTEGER NOT NULL DEFAULT 0,
    conflicts INTEGER NOT NULL DEFAULT 0,
    reserved INTEGER NOT NULL DEFAULT 0,
    raw_digest TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS collection_request_day ON collection_requests(quota_date,state);

CREATE TABLE IF NOT EXISTS device_invitations (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    code_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    used INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS devices (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    desired_mode TEXT NOT NULL DEFAULT 'suspended',
    actual_mode TEXT NOT NULL DEFAULT 'unknown',
    suspension_id TEXT NOT NULL,
    control_revision INTEGER NOT NULL DEFAULT 0,
    executed_revision INTEGER NOT NULL DEFAULT 0,
    policy_version INTEGER NOT NULL DEFAULT 1,
    received_version INTEGER NOT NULL DEFAULT 0,
    applied_version INTEGER NOT NULL DEFAULT 0,
    local_sequence INTEGER NOT NULL DEFAULT 0,
    password_ready INTEGER NOT NULL DEFAULT 0,
    cycle_id TEXT NOT NULL DEFAULT '',
    phase TEXT NOT NULL DEFAULT 'NotReady',
    last_seen TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS device_policies (
    device_id TEXT NOT NULL REFERENCES devices(id),
    version INTEGER NOT NULL,
    policy_json TEXT NOT NULL,
    PRIMARY KEY(device_id,version)
);
CREATE TABLE IF NOT EXISTS device_commands (
    device_id TEXT NOT NULL REFERENCES devices(id),
    operation_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    kind TEXT NOT NULL,
    suspension_id TEXT NOT NULL,
    expected_suspension_id TEXT NOT NULL,
    request_json TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    PRIMARY KEY(device_id,operation_id),
    UNIQUE(device_id,revision)
);
CREATE TABLE IF NOT EXISTS device_events (
    device_id TEXT NOT NULL REFERENCES devices(id),
    event_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    event_json TEXT NOT NULL,
    PRIMARY KEY(device_id,event_id),
    UNIQUE(device_id,sequence)
);
CREATE TABLE IF NOT EXISTS quiz_sessions (
    id TEXT PRIMARY KEY,
    device_id TEXT NOT NULL REFERENCES devices(id),
    cycle_id TEXT NOT NULL,
    policy_version INTEGER NOT NULL,
    token TEXT NOT NULL UNIQUE,
    pool_json TEXT NOT NULL,
    assignment_id TEXT NOT NULL,
    question_index INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'active',
    created_at TEXT NOT NULL,
    UNIQUE(device_id,cycle_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS quiz_device_active ON quiz_sessions(device_id) WHERE state IN ('active','passed');
CREATE TABLE IF NOT EXISTS quiz_answers (
    session_id TEXT NOT NULL REFERENCES quiz_sessions(id),
    request_id TEXT NOT NULL,
    request_json TEXT NOT NULL,
    response_json TEXT NOT NULL,
    PRIMARY KEY(session_id,request_id)
);
CREATE TABLE IF NOT EXISTS quiz_question_stats (
    device_id TEXT NOT NULL REFERENCES devices(id),
    question_id TEXT NOT NULL REFERENCES questions(id),
    attempts INTEGER NOT NULL CHECK(attempts > 0),
    wrong_answers INTEGER NOT NULL CHECK(wrong_answers BETWEEN 0 AND attempts),
    review_level INTEGER NOT NULL CHECK(review_level BETWEEN 0 AND 4),
    last_answered_at TEXT NOT NULL,
    last_wrong_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(device_id,question_id)
);
CREATE INDEX IF NOT EXISTS quiz_review_weights ON quiz_question_stats(device_id) WHERE review_level > 0;
CREATE TABLE IF NOT EXISTS reminders (
    id TEXT PRIMARY KEY,
    content TEXT NOT NULL,
    send_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS reminder_deliveries (
    id TEXT PRIMARY KEY,
    reminder_id TEXT NOT NULL REFERENCES reminders(id),
    device_id TEXT NOT NULL REFERENCES devices(id),
    state TEXT NOT NULL DEFAULT 'pending',
    delivered_at TEXT NOT NULL DEFAULT '',
    displayed_at TEXT NOT NULL DEFAULT '',
    UNIQUE(reminder_id,device_id)
);

CREATE TABLE IF NOT EXISTS client_catalog_state (
    id INTEGER PRIMARY KEY CHECK(id=1),
    epoch TEXT NOT NULL,
    generation INTEGER NOT NULL DEFAULT 0,
    materialized INTEGER NOT NULL DEFAULT -1
);
INSERT OR IGNORE INTO client_catalog_state(id,epoch) VALUES(1,lower(hex(randomblob(16))));
CREATE TABLE IF NOT EXISTS client_catalog_current (
    question_id TEXT PRIMARY KEY,
    payload_json TEXT NOT NULL,
    content_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS client_catalog_changes (
    revision INTEGER PRIMARY KEY AUTOINCREMENT,
    question_id TEXT NOT NULL,
    deleted INTEGER NOT NULL,
    payload_json TEXT NOT NULL,
    content_digest TEXT NOT NULL,
    chain_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS client_telemetry (
    device_id TEXT PRIMARY KEY REFERENCES devices(id),
    payload_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS client_attempts (
    device_id TEXT NOT NULL REFERENCES devices(id),
    event_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    request_json TEXT NOT NULL,
    correct INTEGER NOT NULL,
    received_at TEXT NOT NULL,
    PRIMARY KEY(device_id,event_id),
    UNIQUE(device_id,sequence)
);

CREATE TABLE IF NOT EXISTS license_issues (
    serial INTEGER PRIMARY KEY AUTOINCREMENT,
    license_id TEXT NOT NULL UNIQUE,
    machine_id TEXT NOT NULL,
    operation_id TEXT NOT NULL UNIQUE,
    request_json TEXT NOT NULL,
    claims_json TEXT NOT NULL,
    code TEXT NOT NULL,
    remark TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_license_issues_machine ON license_issues(machine_id,serial);
CREATE TABLE IF NOT EXISTS device_licenses (
    device_id TEXT PRIMARY KEY REFERENCES devices(id),
    machine_id TEXT NOT NULL,
    claims_json TEXT NOT NULL,
    state TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS client_releases (
    id TEXT PRIMARY KEY,
    version TEXT NOT NULL,
    platform TEXT NOT NULL,
    manifest_json TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 0 CHECK(active IN (0,1)),
    UNIQUE(version,platform)
);
CREATE UNIQUE INDEX IF NOT EXISTS client_releases_active ON client_releases(platform) WHERE active=1;

CREATE TABLE IF NOT EXISTS android_releases (
    id TEXT PRIMARY KEY,
    version_code INTEGER NOT NULL UNIQUE,
    release_json TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 0 CHECK(active IN (0,1))
);
CREATE UNIQUE INDEX IF NOT EXISTS android_releases_active ON android_releases(active) WHERE active=1;
