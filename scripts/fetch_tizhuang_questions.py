"""按免费额度获取首批二年级题目，并保留原始数据和请求范围。"""

from __future__ import annotations

import argparse
from collections import Counter
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


API_BASE = "https://tizhuang.qcscience.cc/api"
PROJECT_ROOT = Path(__file__).resolve().parents[1]
SCOPES = (
    {"subject_id": 1, "subject_name": "语文", "edition_name": "人教部编2024", "target": 100},
    {"subject_id": 2, "subject_name": "数学", "edition_name": "北师大版2024", "target": 100},
)
QUERY_VARIANTS = (
    {"name": "textbook_auto_text", "edition": True, "auto_gradable": "true", "has_images": "false"},
    {"name": "textbook_text", "edition": True, "has_images": "false"},
    {"name": "textbook_any", "edition": True},
    {"name": "grade2_upper_text_needs_textbook_mapping", "edition": False, "has_images": "false"},
    {"name": "grade2_upper_any_needs_textbook_mapping", "edition": False},
    {"name": "grade2_2026_auto_text_needs_textbook_mapping", "edition": False, "auto_gradable": "true", "has_images": "false", "year": 2026},
    {"name": "grade2_2025_auto_text_needs_textbook_mapping", "edition": False, "auto_gradable": "true", "has_images": "false", "year": 2025},
)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *_args, **_kwargs):
        return None


def now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def write_json(path: Path, value: object) -> None:
    temporary = path.with_suffix(path.suffix + ".tmp")
    temporary.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    temporary.replace(path)


def request_json(path: str, key: str | None = None, **parameters: object) -> object:
    query = urllib.parse.urlencode(parameters)
    url = API_BASE + path + ("?" + query if query else "")
    headers = {"User-Agent": "QuizLockQuestionImport/1.0", "Accept": "application/json"}
    if key is not None:
        headers["X-API-Key"] = key
    request = urllib.request.Request(url, headers=headers)
    # 禁止重定向，避免凭据被带到其他地址；计费请求不自动重试。
    with urllib.request.build_opener(NoRedirect()).open(request, timeout=120) as response:
        return json.load(response)


def effective_remaining(quota: dict) -> int:
    remaining = int(quota["remaining"])
    if quota.get("member_remaining") is not None:
        remaining = min(remaining, int(quota["member_remaining"]))
    return max(0, remaining)


def run(key_file: Path) -> Path:
    key = key_file.read_text(encoding="utf-8").strip()
    if not key.startswith("qsk_") or any(character.isspace() for character in key):
        raise ValueError("凭据文件格式不正确")
    quota = request_json("/v1/quota", key)
    if quota["plan"] != "free":
        raise ValueError("当前账户不是已约定的免费计划，已停止取题")
    output = PROJECT_ROOT / "data" / "question-bank" / (quota["date"] + "-batch01")
    output.mkdir(parents=True, exist_ok=True)
    raw_path = output / "source-questions.jsonl"
    manifest_path = output / "manifest.json"
    catalog_path = output / "catalog.json"
    records = []
    if raw_path.exists():
        records = [json.loads(line) for line in raw_path.read_text(encoding="utf-8").splitlines() if line]
    seen = {record["question"]["id"] for record in records}
    if len(seen) != len(records):
        raise ValueError("已有文件存在重复来源 ID，已停止以免重复消耗额度")
    if manifest_path.exists():
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        if manifest.get("pending_request"):
            pending = manifest["pending_request"]
            before = pending["quota_before"]
            # 明确返回服务端错误且额度未变化时，保留失败记录后允许续取；超时不盲目重试。
            if manifest.get("http_status", 0) >= 500 and quota["date"] == before["date"] and quota["used"] == before["used"]:
                manifest.setdefault("incidents", []).append({"failed_request": pending, "http_status": manifest["http_status"], "reconciled_quota": quota})
                manifest.pop("pending_request")
            else:
                raise ValueError("上次计费请求结果尚未确认，需先核对额度和已保存数据")
        if manifest.get("error_type"):
            manifest.setdefault("incidents", []).append({name: manifest.get(name) for name in ("error_type", "http_status", "updated_at", "quota_after")})
            manifest.pop("error_type", None)
            manifest.pop("http_status", None)
    else:
        manifest = {
            "provider": "tizhuang",
            "quota_date": quota["date"],
            "created_at": now(),
            "target": 200,
            "quota_before": quota,
            "requests": [],
            "status": "collecting",
        }
    write_json(manifest_path, manifest)

    if catalog_path.exists():
        catalog = json.loads(catalog_path.read_text(encoding="utf-8"))
    else:
        catalog = {"provider": "tizhuang", "retrieved_at": now(), "grade_id": 121, "subjects": []}
        for scope in SCOPES:
            editions = request_json("/v1/meta/editions", subject_id=scope["subject_id"], phase_id=1, grade_id=121)
            matches = [edition for edition in editions if edition["name"] == scope["edition_name"]]
            if len(matches) != 1:
                raise ValueError("教材目录无法唯一匹配：" + scope["edition_name"])
            edition = matches[0]
            chapters = request_json("/v1/meta/chapters", subject_id=scope["subject_id"], phase_id=1, grade_id=121, edition_id=edition["id"], limit=1000)
            if len(chapters) >= 1000:
                raise ValueError("章节达到接口返回上限，目录完整性需先确认")
            # 接口可能混入下册，保留真实返回范围，题库目录只选上册节点。
            selected = [chapter for chapter in chapters if chapter.get("grade_id") == 121]
            catalog["subjects"].append({**scope, "edition_id": edition["id"], "chapters": selected, "source_chapter_count": len(chapters)})
        write_json(catalog_path, catalog)

    try:
        for scope in catalog["subjects"]:
            matching_records = [record for record in records if record["scope"]["subject_id"] == scope["subject_id"]]
            saved = len(matching_records)
            progress = manifest.setdefault("subject_progress", {}).setdefault(str(scope["subject_id"]), {"variant": 0, "offset": 0})
            offset = progress["offset"]
            while saved < scope["target"] and len(records) < 200:
                if progress["variant"] >= len(QUERY_VARIANTS):
                    raise ValueError("该科目二年级上册范围没有更多题，未扩大到其他年级")
                variant = QUERY_VARIANTS[progress["variant"]]
                quota = request_json("/v1/quota", key)
                if quota["date"] != manifest["quota_date"]:
                    raise ValueError("服务端额度日发生变化，已停止当前批次")
                if effective_remaining(quota) <= 0:
                    raise ValueError("当天免费额度已用完")
                # 首页先取 20 题观察真实结构，后续每批最多 40 题。
                limit = min(20 if not manifest["requests"] else 40, scope["target"] - saved, 200 - len(records), effective_remaining(quota))
                parameters = {"subject_id": scope["subject_id"], "grade_id": 121, "offset": offset, "limit": limit, "random_order": "false"}
                if variant["edition"]:
                    parameters["edition_id"] = scope["edition_id"]
                for parameter in ("auto_gradable", "has_images", "year"):
                    if parameter in variant:
                        parameters[parameter] = variant[parameter]
                pending = {"subject_id": scope["subject_id"], "parameters": parameters, "started_at": now(), "quota_before": quota}
                manifest["pending_request"] = pending
                write_json(manifest_path, manifest)
                print(json.dumps({"event": "request", "subject": scope["subject_name"], "variant": variant["name"], "offset": offset, "limit": limit, "saved_total": len(records), "remaining": effective_remaining(quota)}, ensure_ascii=False), flush=True)
                response = request_json("/v1/questions", key, **parameters)
                # 先保存整个成功响应，之后即使入库校验失败也不会丢掉已计费数据。
                response_path = output / ("response-%02d.json" % (len(manifest["requests"]) + 1))
                write_json(response_path, {"request": parameters, "received_at": now(), "response": response})
                items = response["items"]
                if response["count"] != len(items) or len(items) > limit:
                    raise ValueError("返回题量与接口约定不一致；原响应已保存")
                new_records = []
                for question in items:
                    question_id = question["id"]
                    if question_id in seen:
                        continue
                    seen.add(question_id)
                    record = {
                        "provider": "tizhuang",
                        "imported_at": now(),
                        "scope": {"subject_id": scope["subject_id"], "subject_name": scope["subject_name"], "grade": 2, "grade_id": 121, "semester": "上册", "edition_id": scope["edition_id"], "edition_name": scope["edition_name"]},
                        "textbook_mapping_status": "provider_edition_filter" if variant["edition"] else "needs_review",
                        "lesson_mapping_status": "not_returned_by_provider",
                        "question": question,
                    }
                    new_records.append(record)
                with raw_path.open("a", encoding="utf-8", newline="\n") as stream:
                    for record in new_records:
                        stream.write(json.dumps(record, ensure_ascii=False) + "\n")
                    stream.flush()
                    os.fsync(stream.fileno())
                records.extend(new_records)
                saved += len(new_records)
                offset += len(items)
                progress["offset"] = offset
                pending.update({"finished_at": now(), "returned": len(items), "new_records": len(new_records), "response_file": response_path.name, "quota_used_today": response["quota_used_today"], "quota_remaining_today": response["quota_remaining_today"]})
                manifest["requests"].append(pending)
                manifest.pop("pending_request", None)
                manifest["saved_count"] = len(records)
                manifest["updated_at"] = now()
                write_json(manifest_path, manifest)
                print(json.dumps({"event": "saved", "subject": scope["subject_name"], "new_records": len(new_records), "saved_total": len(records), "remaining": response["quota_remaining_today"]}, ensure_ascii=False), flush=True)
                if not items:
                    progress["variant"] += 1
                    progress["offset"] = 0
                    offset = 0
                    write_json(manifest_path, manifest)
                    print(json.dumps({"event": "empty_scope", "subject": scope["subject_name"], "next_variant": progress["variant"], "message": "逐步放宽技术筛选；未限定教材的题明确标为待匹配"}, ensure_ascii=False), flush=True)
                time.sleep(1)
        manifest["quota_after"] = request_json("/v1/quota", key)
        manifest["saved_count"] = len(records)
        manifest["subject_counts"] = dict(Counter(record["scope"]["subject_name"] for record in records))
        manifest["question_type_counts"] = dict(Counter(record["question"].get("question_type") or "未标注" for record in records))
        manifest["completed_at"] = now()
        manifest["status"] = "complete" if len(records) == 200 else "partial"
        write_json(manifest_path, manifest)
        print(json.dumps({"event": "finished", "path": str(output), "count": len(records), "subjects": manifest["subject_counts"], "types": manifest["question_type_counts"], "quota": manifest["quota_after"]}, ensure_ascii=False), flush=True)
        return output
    except Exception as error:
        manifest["status"] = "needs_review" if manifest.get("pending_request") else "partial"
        manifest["error_type"] = type(error).__name__
        if isinstance(error, urllib.error.HTTPError):
            manifest["http_status"] = error.code
        manifest["saved_count"] = len(records)
        manifest["updated_at"] = now()
        try:
            manifest["quota_after"] = request_json("/v1/quota", key)
        except Exception:
            pass
        write_json(manifest_path, manifest)
        raise


def main() -> int:
    sys.stdout.reconfigure(encoding="utf-8")
    sys.stderr.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    local_data = os.environ.get("LOCALAPPDATA", str(Path.home() / "AppData" / "Local"))
    parser.add_argument("--key-file", type=Path, default=Path(local_data) / "QuizLock" / "secrets" / "tizhuang-api-key.txt")
    arguments = parser.parse_args()
    try:
        run(arguments.key_file)
        return 0
    except Exception as error:
        # 不输出响应正文、请求头或完整异常对象，避免凭据进入日志。
        print(json.dumps({"event": "stopped", "error_type": type(error).__name__, "message": str(error) if isinstance(error, ValueError) else "请求失败；已保存进度，需核对本批 manifest"}, ensure_ascii=False), file=sys.stderr, flush=True)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
