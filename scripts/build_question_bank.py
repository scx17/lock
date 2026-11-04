"""把已保存的真实题目整理为只含草稿的 SQLite 题库，并生成质量报告。"""

from __future__ import annotations

import argparse
from collections import Counter
from datetime import datetime, timezone
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import sqlite3
import sys


PROJECT_ROOT = Path(__file__).resolve().parents[1]


class PlainText(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.parts: list[str] = []
        self.tags: set[str] = set()
        self.hidden = 0

    def handle_starttag(self, tag, _attributes):
        self.tags.add(tag)
        if tag in {"script", "style"}:
            self.hidden += 1
        if tag in {"br", "p", "div", "li", "tr"}:
            self.parts.append("\n")

    def handle_endtag(self, tag):
        if tag in {"script", "style"}:
            self.hidden = max(0, self.hidden - 1)
        if tag in {"p", "div", "li", "tr"}:
            self.parts.append("\n")

    def handle_data(self, value):
        if not self.hidden:
            self.parts.append(value)


def plain(value: str | None) -> str:
    parser = PlainText()
    parser.feed(value or "")
    lines = [re.sub(r"[\t \u00a0]+", " ", line).strip() for line in "".join(parser.parts).splitlines()]
    return "\n".join(line for line in lines if line)


def encode(value: object) -> str:
    return json.dumps(value, ensure_ascii=False)


def classify(question: dict) -> dict:
    kind = question.get("question_type") or "未标注"
    options = [{"id": key, "text": plain(value)} for key, value in (question.get("options") or {}).items()]
    answer = plain(question.get("answer"))
    reference = plain(question.get("answer_html"))
    reasons = []
    grading_kind = None
    correct_ids = None
    if not question.get("is_auto_gradable"):
        reasons.append("provider_not_auto_gradable")
    if not answer and not reference:
        reasons.append("missing_answer")
    if question.get("subquestions"):
        reasons.append("compound_question_requires_split")
    parser = PlainText()
    parser.feed(question.get("title_html") or question.get("title") or "")
    for value in (question.get("options_html") or {}).values():
        parser.feed(value)
    if parser.tags & {"img", "svg", "math", "table", "iframe", "script", "object", "embed"}:
        reasons.append("media_or_complex_html_requires_review")
    if question.get("has_images") or question.get("image_urls"):
        reasons.append("media_requires_review")
    if kind == "判断题":
        boolean_answers = {"√": "T", "正确": "T", "对": "T", "×": "F", "错误": "F", "错": "F"}
        if answer in boolean_answers:
            grading_kind = "true_false"
            options = [{"id": "T", "text": "正确"}, {"id": "F", "text": "错误"}]
            correct_ids = [boolean_answers[answer]]
        else:
            reasons.append("unrecognized_boolean_answer")
    elif kind == "单选题":
        ids = {option["id"] for option in options}
        if len(options) >= 2 and answer in ids and len(answer) == 1:
            grading_kind = "single_choice"
            correct_ids = [answer]
        else:
            reasons.append("invalid_single_choice_structure")
        if any(not option["text"] for option in options) or len({option["text"] for option in options}) != len(options):
            reasons.append("empty_or_duplicate_options")
    else:
        reasons.append("requires_editor_normalization")
    if grading_kind is None:
        reasons.append("no_atomic_grading_rule")
    return {
        "grading_kind": grading_kind,
        "options": options,
        "correct_option_ids": correct_ids,
        "structure_status": "machine_checkable" if not reasons else "needs_review",
        "review_reasons": sorted(set(reasons)),
        "reference_answer_text": reference,
    }


SCHEMA = """
PRAGMA foreign_keys = ON;
CREATE TABLE metadata (key TEXT PRIMARY KEY, value_json TEXT NOT NULL);
CREATE TABLE subjects (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE textbooks (
    id INTEGER PRIMARY KEY, subject_id INTEGER NOT NULL REFERENCES subjects(id),
    name TEXT NOT NULL, grade INTEGER NOT NULL, semester TEXT NOT NULL,
    validation_status TEXT NOT NULL
);
CREATE TABLE lessons (
    id INTEGER PRIMARY KEY, textbook_id INTEGER NOT NULL REFERENCES textbooks(id),
    parent_id INTEGER, name TEXT NOT NULL, provider_grade_id INTEGER NOT NULL
);
CREATE TABLE questions (
    provider_id INTEGER PRIMARY KEY, subject_id INTEGER NOT NULL REFERENCES subjects(id),
    provider_grade_id INTEGER, grade INTEGER NOT NULL, semester TEXT,
    requested_grade_id INTEGER NOT NULL, requested_textbook_id INTEGER REFERENCES textbooks(id),
    textbook_mapping_status TEXT NOT NULL, source_year INTEGER, source_type TEXT NOT NULL,
    prompt_text TEXT NOT NULL, prompt_html TEXT NOT NULL, options_json TEXT NOT NULL,
    grading_kind TEXT, correct_answer_json TEXT,
    reference_answer_html TEXT NOT NULL, reference_answer_text TEXT NOT NULL,
    explanation_html TEXT NOT NULL, provider_auto_gradable INTEGER NOT NULL,
    structure_status TEXT NOT NULL, publication_status TEXT NOT NULL,
    knowledge_labels TEXT NOT NULL, source_name TEXT, content_hash TEXT,
    review_reasons_json TEXT NOT NULL, raw_json TEXT NOT NULL
);
CREATE INDEX questions_subject_structure ON questions(subject_id, structure_status);
CREATE TABLE question_lessons (
    question_id INTEGER NOT NULL REFERENCES questions(provider_id),
    lesson_id INTEGER NOT NULL REFERENCES lessons(id), verified INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(question_id, lesson_id)
);
"""


def build(batch: Path) -> dict:
    records = [json.loads(line) for line in (batch / "source-questions.jsonl").read_text(encoding="utf-8").splitlines() if line]
    catalog = json.loads((batch / "catalog.json").read_text(encoding="utf-8"))
    manifest = json.loads((batch / "manifest.json").read_text(encoding="utf-8"))
    if len(records) != 200 or len({record["question"]["id"] for record in records}) != 200:
        raise ValueError("本批必须包含恰好 200 个不同的来源题目 ID")
    database = batch / "questions.sqlite3"
    temporary = batch / "questions.sqlite3.tmp"
    normalized = [(record, classify(record["question"])) for record in records]
    if temporary.exists():
        raise ValueError("存在未确认的临时数据库，已停止覆盖")
    connection = sqlite3.connect(temporary)
    try:
        connection.executescript(SCHEMA)
        connection.execute("INSERT INTO metadata VALUES (?, ?)", ("schema_version", "1"))
        connection.execute("INSERT INTO metadata VALUES (?, ?)", ("quota_date", encode(manifest["quota_date"])))
        for subject in catalog["subjects"]:
            connection.execute("INSERT INTO subjects VALUES (?, ?)", (subject["subject_id"], subject["subject_name"]))
            connection.execute("INSERT INTO textbooks VALUES (?, ?, ?, ?, ?, ?)", (subject["edition_id"], subject["subject_id"], subject["edition_name"], 2, "上册", "directory_only_unverified_school_revision"))
            for lesson in subject["chapters"]:
                connection.execute("INSERT INTO lessons VALUES (?, ?, ?, ?, ?)", (lesson["id"], subject["edition_id"], lesson.get("parent_id") or None, lesson["name"], lesson["grade_id"]))
        for record, result in normalized:
            question = record["question"]
            scope = record["scope"]
            provider_grade = question.get("grade_id")
            # 题源实际返回的是全年级 120，不能因请求了 121 就冒充上册课次已经验证。
            actual_semester = "上册" if provider_grade == 121 else "下册" if provider_grade == 122 else None
            row = (
                question["id"], scope["subject_id"], provider_grade, 2, actual_semester,
                scope["grade_id"], scope["edition_id"], record["textbook_mapping_status"],
                question.get("year"), question.get("question_type") or "未标注",
                plain(question.get("title") or question.get("title_html")), question.get("title_html") or question.get("title") or "",
                encode(result["options"]), result["grading_kind"],
                encode({"option_ids": result["correct_option_ids"]}) if result["correct_option_ids"] is not None else None,
                question.get("answer_html") or "", result["reference_answer_text"],
                question.get("analysis_html") or question.get("analysis") or "", int(bool(question.get("is_auto_gradable"))),
                result["structure_status"], "draft", question.get("knowledges") or "", question.get("source"),
                question.get("content_hash"), encode(result["review_reasons"]), encode(question),
            )
            connection.execute("INSERT INTO questions VALUES (" + ",".join("?" for _ in row) + ")", row)
        connection.commit()
        if connection.execute("PRAGMA integrity_check").fetchone()[0] != "ok":
            raise ValueError("SQLite 完整性检查失败")
        if connection.execute("PRAGMA foreign_key_check").fetchall():
            raise ValueError("SQLite 外键检查失败")
    finally:
        connection.close()
    temporary.replace(database)
    questions = [record["question"] for record in records]
    report = {
        "generated_at": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        "quota_date": manifest["quota_date"],
        "records": len(records),
        "unique_provider_ids": len({question["id"] for question in questions}),
        "unique_provider_content_hashes": len({question.get("content_hash") for question in questions}),
        "subject_counts": dict(Counter(record["scope"]["subject_name"] for record in records)),
        "source_type_counts": dict(Counter(question.get("question_type") for question in questions)),
        "source_year_counts": dict(Counter(str(question.get("year")) for question in questions)),
        "provider_grade_counts": dict(Counter(str(question.get("grade_id")) for question in questions)),
        "structure_counts": dict(Counter(result["structure_status"] for _, result in normalized)),
        "grading_kind_counts": dict(Counter(result["grading_kind"] or "pending" for _, result in normalized)),
        "all_publication_status": "draft",
        "verified_lesson_links": 0,
        "catalog_lesson_nodes": sum(len(subject["chapters"]) for subject in catalog["subjects"]),
        "plain_answer_nonempty": sum(bool(plain(question.get("answer"))) for question in questions),
        "reference_answer_text_nonempty": sum(bool(plain(question.get("answer_html"))) for question in questions),
        "standalone_analysis_nonempty": sum(bool(plain(question.get("analysis") or question.get("analysis_html"))) for question in questions),
        "source_image_flags": sum(bool(question.get("has_images")) for question in questions),
        "review_reason_counts": dict(Counter(reason for _, result in normalized for reason in result["review_reasons"])),
        "quota_before": manifest["quota_before"],
        "quota_after": manifest["quota_after"],
        "observations": [
            "请求上册返回了全年级标记120，因此题目的册次及具体课尚未核准；目录不等于题目已经按课映射。",
            "语文答案主要位于answer_html，包含多空、开放答案或略，不能把整段参考答案作为输入题的精确答案。",
            "数学题包含美元符号分隔的LaTeX；只去掉HTML不能完成正确显示。",
            "独立analysis字段为空不等于完全没有解题说明，部分数学步骤在answer_html中。",
            "machine_checkable仅表示结构可判，不代表答案和教材归属已经人工审核；全部保持草稿。",
        ],
        "specific_review_examples": [
            {"provider_id": 33360890, "issue": "题干是长度测量，知识点标签却为长方体和正方体的表面积，不能按标签直接映射课次。"},
            {"provider_id": 33361765, "issue": "身高测量题标为比例尺应用题，知识点标签需要核对。"},
            {"provider_id": 4927032, "issue": "选择题字段没有分离选项且答案为B|C，需要人工确认题型。"},
            {"provider_id": 4930937, "issue": "左右方向两问答案为A|B，不能直接当成无序多选答案。"},
            {"provider_id": 7027841, "issue": "赠汪伦参考答案出现疑似错字“进我情”，发布前应核对原文。"},
        ],
    }
    available_ids = {question["id"] for question in questions}
    report["specific_review_examples"] = [example for example in report["specific_review_examples"] if example["provider_id"] in available_ids]
    (batch / "quality-report.json").write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return report


def main() -> int:
    sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--batch", type=Path, required=True)
    report = build(parser.parse_args().batch.resolve())
    print(encode({"event": "built", "count": report["records"], "structures": report["structure_counts"], "grading_kinds": report["grading_kind_counts"], "all_draft": True, "verified_lesson_links": 0}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
