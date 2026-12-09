#!/usr/bin/env python3
"""HTTP acceptance against the disposable compose project, using only the standard library."""
import http.cookiejar
import json
from pathlib import Path
import sys
import urllib.error
import urllib.request
import uuid

phase, origin, state_path = sys.argv[1:]

class Client:
    def __init__(self):
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.csrf = None

    def call(self, path, method="GET", data=None, expected=200, headers=None, raw=False):
        request_headers = {"Origin": origin, **(headers or {})}
        if data is not None:
            request_headers["Content-Type"] = "application/json"
        if self.csrf and method != "GET":
            request_headers["X-CSRF-Token"] = self.csrf
        req = urllib.request.Request(origin + path, method=method, headers=request_headers,
                                     data=json.dumps(data).encode() if data is not None else None)
        try:
            response = self.opener.open(req, timeout=15)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            body = response.read()
            assert response.status == expected, (method, path, response.status, expected, body.decode(errors="replace"))
            if raw:
                return body.decode()
            return json.loads(body) if body else None

    def login(self, login, password):
        result = self.call("/api/v1/session", "POST", {"login": login, "password": password})
        self.csrf = result["csrf_token"]
        return result

    def report(self, url, data, key=None, expected=201):
        token = url.rsplit("/", 1)[-1]
        return self.call("/api/v1/public/qr/" + token + "/reports", "POST", data,
                         expected=expected, headers={"Idempotency-Key": key or str(uuid.uuid4())})


def passed(message):
    print("PASS", message, flush=True)


public = Client()
public.call("/readyz", expected=204)
admin = Client()
admin.login("admin@test.ru", "admin")
if phase == "initial":
    overview = admin.call("/api/v1/admin/overview?days=1")
    assert len(overview["buildings"]) == 2
    locations = admin.call("/api/v1/admin/locations?limit=100")["items"]
    room = next(item for item in locations if item["address"]["building_name"] == "Кронверкский проспект, 49" and item["address"]["room"] == "Туалет женский")
    other = next(item for item in locations if item["address"]["building_name"] == "Улица Ломоносова, 9" and item["address"]["room"] == "Туалет мужской")
    for item in locations:
        if item["address"]["room"].startswith("Туалет"):
            page = public.call("/q/" + item["qr_url"].rsplit("/", 1)[-1], raw=True)
            assert item["address"]["room"] in page and item["address"]["building_name"] in page
    passed("clean database migrated; both campuses and four restroom QR forms created")

    cleaner, cleaner2 = Client(), Client()
    cleaner.login("cleaner@test.ru", "cleaner")
    cleaner2.login("cleaner2.kron@test.ru", "cleaner")
    for user in [cleaner, cleaner2]:
        user.call("/api/v1/worker/shift/actions", "POST", {"action": "START"})
    cleaner.call("/api/v1/admin/users", expected=403)
    cleaner.call("/api/v1/admin/dashboard", expected=403)
    passed("employees start their own shifts; direct admin requests forbidden")

    key = str(uuid.uuid4())
    receipt = public.report(room["qr_url"], {"problem_type": "MISSING_SUPPLIES", "comment": "Нет бумаги"}, key)
    replay = public.report(room["qr_url"], {"problem_type": "MISSING_SUPPLIES", "comment": "Нет бумаги"}, key, 200)
    assert receipt == replay
    public.report(room["qr_url"], {"problem_type": "FULL_BIN", "comment": "Урна полная"})
    public.report(room["qr_url"], {})
    tasks = admin.call("/api/v1/admin/dashboard?period=all&status=active")["items"]
    task = next(item for item in tasks if item["room"] == "Туалет женский" and item["building"] == room["address"]["building_name"])
    detail = admin.call("/api/v1/admin/tasks/" + task["id"])
    assert detail["report_count"] == 3 and detail["problem_types"] == ["MISSING_SUPPLIES", "FULL_BIN"]
    assert "Нет бумаги" in detail["comment"] and "Урна полная" in detail["comment"]
    passed("empty form accepted; distinct problems merged; retry did not duplicate the report")

    first = cleaner.call("/api/v1/worker/tasks/" + task["id"] + "/claim", "POST", {})
    cleaner.call("/api/v1/worker/assignments/" + first["assignment_id"] + "/actions", "POST", {"action": "DECLINE"})
    queue = cleaner2.call("/api/v1/worker/tasks/available")["tasks"]
    assert any(item["task_id"] == task["id"] and item["task_status"] == "CREATED" for item in queue)
    second = cleaner2.call("/api/v1/worker/tasks/" + task["id"] + "/claim", "POST", {})
    cleaner.call("/api/v1/worker/assignments/" + first["assignment_id"] + "/actions", "POST", {"action": "COMPLETE"}, expected=409)
    cleaner2.call("/api/v1/worker/assignments/" + second["assignment_id"] + "/actions", "POST", {"action": "COMPLETE"})
    final = admin.call("/api/v1/admin/tasks/" + task["id"])
    assert final["status"] == "COMPLETED"
    history = admin.call("/api/v1/admin/tasks/" + task["id"] + "/history")["items"]
    assert any(item["kind"] == "REQUEUED" for item in history) and any(item["kind"] == "COMPLETED" for item in history)
    passed("decline returns task to queue; another employee completes it; stale completion rejected; journal preserved")

    scoped = Client()
    scoped.login("admin.kron@test.ru", "admin")
    restricted = scoped.call("/api/v1/admin/overview?days=1")
    assert len(restricted["buildings"]) == 1 and len(restricted["staff"]) == 2
    scoped.call("/api/v1/admin/overview?days=1&building_id=" + other["address"]["building_id"], expected=403)
    scoped.call("/api/v1/admin/locations/" + other["address"]["id"] + "/sign", expected=403)
    passed("building admin cannot read another campus statistics or QR signs")

    public.report(other["qr_url"], {})
    stats = scoped.call("/api/v1/admin/overview?days=1")["statistics"]
    baseline = overview["statistics"]
    assert stats["completed"] >= 1 and stats["reports"] >= 3
    global_stats = admin.call("/api/v1/admin/overview?days=1")["statistics"]
    assert global_stats["reports"] == baseline["reports"] + 4
    assert global_stats["total"] == baseline["total"] + 2
    assert global_stats["completed"] == baseline["completed"] + 1
    assert all("reaction" not in field for field in global_stats)
    passed("statistics include current period and building; reaction time is absent")

    old_url = room["qr_url"]
    scoped.call("/api/v1/admin/locations/" + room["address"]["id"] + "/qr", "POST", expected=204)
    public.call("/q/" + old_url.rsplit("/", 1)[-1], expected=404, raw=True)
    public.report(old_url, {}, expected=404)
    updated = next(item for item in scoped.call("/api/v1/admin/locations?limit=100")["items"] if item["address"]["id"] == room["address"]["id"])
    sign = scoped.call("/api/v1/admin/locations/" + room["address"]["id"] + "/sign", raw=True)
    assert "Нужна уборка?" in sign and "data:image/png;base64," in sign and 'class="url"' not in sign
    passed("QR rotated; old link and submission rejected; printable sign contains new QR")

    suffix = uuid.uuid4().hex[:8]
    new_login = "acceptance-" + suffix + "@test.ru"
    scoped.call("/api/v1/admin/users", "POST", {"login": new_login, "password": "demo-password", "name": "Приёмочный сотрудник", "role": "WORKER", "building_id": room["address"]["building_id"], "active": True}, 204)
    new_cleaner = Client()
    new_cleaner.login(new_login, "demo-password")
    new_cleaner.call("/api/v1/worker/shift/actions", "POST", {"action": "START"})
    new_cleaner.call("/api/v1/worker/push/config")
    public.call("/push-sw.js", raw=True)
    assert public.call("/manifest.webmanifest")["start_url"] == "/worker"
    passed("new employee can log in and start a shift; push setup and PWA assets available")
    Path(state_path).write_text(json.dumps({"task_id": task["id"], "room_id": room["address"]["id"], "old_url": old_url, "new_url": updated["qr_url"], "new_login": new_login, "public_key": new_cleaner.call("/api/v1/worker/push/config")["public_key"]}))
else:
    state = json.loads(Path(state_path).read_text())
    final = admin.call("/api/v1/admin/tasks/" + state["task_id"])
    assert final["status"] == "COMPLETED" and final["report_count"] == 3
    room = next(item for item in admin.call("/api/v1/admin/locations?limit=100")["items"] if item["address"]["id"] == state["room_id"])
    assert room["qr_url"] == state["new_url"]
    public.call("/q/" + state["old_url"].rsplit("/", 1)[-1], expected=404, raw=True)
    employee = Client()
    employee.login(state["new_login"], "demo-password")
    assert employee.call("/api/v1/worker/push/config")["public_key"] == state["public_key"]
    passed("service restart preserves completed task, reports, rotated QR, new employee and VAPID key")
