#!/usr/bin/env python3
"""Check Redis or run one disposable Streams exercise through the staging VM."""

import json
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tempfile
import uuid


ROOT = Path(__file__).resolve().parent.parent
CA_PATH = "/opt/tickets-staging/selectel-dbaas-ca.pem"
SSH_HOST = "root@178.72.184.147"

REMOTE = r'''
from datetime import datetime, timezone
from concurrent.futures import ThreadPoolExecutor
import json
import socket
import ssl
import sys
import time
import uuid
from urllib.request import Request, urlopen

params = json.loads(sys.stdin.readline())
host = params["host"]
password = params["password"]
mode = params["mode"]

def command(stream, *parts):
    payload = b"*" + str(len(parts)).encode() + b"\r\n"
    for part in parts:
        part = part.encode()
        payload += b"$" + str(len(part)).encode() + b"\r\n" + part + b"\r\n"
    stream.write(payload)
    stream.flush()
    return response(stream)

def response(stream):
    prefix = stream.read(1)
    if not prefix:
        raise RuntimeError("Redis closed the connection")
    line = stream.readline().rstrip(b"\r\n")
    if prefix == b"+":
        return line.decode()
    if prefix == b"-":
        raise RuntimeError("Redis returned an error: " + line.decode())
    if prefix == b":":
        return int(line)
    if prefix == b"$":
        length = int(line)
        if length == -1:
            return None
        data = stream.read(length)
        stream.read(2)
        return data.decode()
    if prefix == b"*":
        return [response(stream) for _ in range(int(line))]
    raise RuntimeError("Unexpected Redis response type")

context = ssl.create_default_context(cafile=params["ca_path"])
with socket.create_connection((host, 6380), timeout=10) as sock:
    with context.wrap_socket(sock, server_hostname=host) as tls:
        tls.settimeout(10)
        with tls.makefile("rwb") as stream:
            assert command(stream, "AUTH", password) == "OK"
            assert command(stream, "PING") == "PONG"
            print("TLS certificate and hostname verified; AUTH OK; PING PONG")
            if mode == "check":
                for setting in ("maxmemory-policy", "maxmemory"):
                    try:
                        result = command(stream, "CONFIG", "GET", setting)
                        print(setting + "=" + str(result[1]))
                    except RuntimeError as error:
                        print(setting + " unavailable: " + str(error))
                try:
                    info = command(stream, "INFO", "memory")
                    fields = dict(line.split(":", 1) for line in info.splitlines()
                                  if ":" in line and not line.startswith("#"))
                    for setting in ("maxmemory", "maxmemory_policy"):
                        if setting in fields:
                            print("INFO " + setting + "=" + fields[setting])
                except RuntimeError as error:
                    print("INFO memory unavailable: " + str(error))
            elif mode == "demo":
                name = params["stream"]
                group = "week17-lab"
                consumer = "first-worker"
                print("stream=" + name)
                try:
                    command(stream, "XGROUP", "CREATE", name, group, "0", "MKSTREAM")
                    task_id = command(stream, "XADD", name, "*", "type", "confirm_booking",
                                      "booking_id", "demo-booking-do-not-process")
                    print("XADD task_id=" + task_id)
                    delivered = command(stream, "XREADGROUP", "GROUP", group, consumer,
                                        "COUNT", "1", "STREAMS", name, ">")
                    assert delivered[0][1][0][0] == task_id
                    print("XREADGROUP delivered=" + task_id)
                    pending = command(stream, "XPENDING", name, group)
                    print("pending_before_ack=" + str(pending[0]))
                    acknowledged = command(stream, "XACK", name, group, task_id)
                    print("XACK count=" + str(acknowledged))
                    pending = command(stream, "XPENDING", name, group)
                    print("pending_after_ack=" + str(pending[0]))
                finally:
                    print("cleanup_deleted_stream=" + str(command(stream, "DEL", name)))
            elif mode == "duplicate":
                booking_id = params["booking_id"]
                with urlopen("http://127.0.0.1:8080/api/bookings/" + booking_id, timeout=5) as reply:
                    booking = json.load(reply)
                if booking.get("id") != booking_id or not booking.get("confirmation_at"):
                    raise RuntimeError("booking must already have confirmation_at")
                print("confirmation_before=" + booking["confirmation_at"])
                created_at = datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
                task_id = command(stream, "XADD", "tickets:confirm:v1", "*",
                                  "version", "1", "type", "confirm_booking",
                                  "booking_id", booking_id, "created_at", created_at)
                print("duplicate_task_id=" + task_id)
            elif mode == "missing_booking":
                booking_id = params["booking_id"]
                created_at = datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
                task_id = command(stream, "XADD", "tickets:confirm:v1", "*",
                                  "version", "1", "type", "confirm_booking",
                                  "booking_id", booking_id, "created_at", created_at)
                print("lab_booking_id=" + booking_id)
                print("task_id=" + task_id)
                deadline = time.monotonic() + 20
                while time.monotonic() < deadline:
                    entries = command(stream, "XREVRANGE", "tickets:confirm:dlq:v1",
                                      "+", "-", "COUNT", "20")
                    for entry_id, flat_fields in entries:
                        fields = dict(zip(flat_fields[::2], flat_fields[1::2]))
                        if fields.get("original_id") == task_id:
                            print("dlq_id=" + entry_id)
                            print("reason=" + fields.get("reason", ""))
                            print("attempts=" + fields.get("attempts", ""))
                            print("source_stream=" + fields.get("source_stream", ""))
                            pending = command(stream, "XPENDING", "tickets:confirm:v1",
                                              "tickets-confirmers", task_id, task_id, "1")
                            print("pending_after_dlq=" + str(len(pending)))
                            if fields.get("reason") != "missing_booking" or pending:
                                raise RuntimeError("unexpected DLQ outcome")
                            break
                    else:
                        time.sleep(0.5)
                        continue
                    break
                else:
                    raise RuntimeError("task did not reach DLQ within 20 seconds")
            elif mode == "queue_snapshot":
                name = "tickets:confirm:v1"
                group = "tickets-confirmers"
                groups = command(stream, "XINFO", "GROUPS", name)
                selected = next((dict(zip(row[::2], row[1::2])) for row in groups
                                 if dict(zip(row[::2], row[1::2])).get("name") == group), None)
                if selected is None:
                    raise RuntimeError("confirmation group is missing")
                pending = command(stream, "XPENDING", name, group)
                lag = selected.get("lag")
                if lag is None:
                    raise RuntimeError("Redis did not provide group lag")
                oldest_ids = []
                if lag:
                    unseen = command(stream, "XRANGE", name,
                                     "(" + selected["last-delivered-id"], "+", "COUNT", "1")
                    if unseen:
                        oldest_ids.append(unseen[0][0])
                if pending[0]:
                    oldest_ids.append(pending[1])
                age = 0 if not oldest_ids else max(
                    0, (int(time.time() * 1000) - int(min(oldest_ids).split("-", 1)[0])) / 1000)
                print("snapshot_utc=" + datetime.now(timezone.utc).isoformat())
                print("stream=tickets:confirm:v1 group=tickets-confirmers")
                print("undelivered=" + str(lag))
                print("pending=" + str(pending[0]))
                print("backlog=" + str(lag + pending[0]))
                print("oldest_waiting_age_seconds=" + f"{age:.3f}")
                print("entries_read=" + str(selected.get("entries-read")))
            elif mode == "control_load":
                base = "http://127.0.0.1:8080"
                with urlopen(base + "/api/events", timeout=5) as reply:
                    events = json.load(reply)
                candidates = [event for event in events if event["remaining"] >= 30]
                if not candidates:
                    raise RuntimeError("no event with 30 free seats")
                event_id = max(candidates, key=lambda event: event["remaining"])["id"]
                def book_and_wait(_):
                    body = json.dumps({"event_id": event_id, "quantity": 1}).encode()
                    request = Request(base + "/api/bookings", data=body,
                                      headers={"Content-Type": "application/json",
                                               "Idempotency-Key": "week17-control-" + uuid.uuid4().hex})
                    with urlopen(request, timeout=10) as reply:
                        booking = json.load(reply)
                    booking_id = booking["id"]
                    deadline = time.monotonic() + 30
                    while time.monotonic() < deadline:
                        with urlopen(base + "/api/bookings/" + booking_id, timeout=5) as reply:
                            state = json.load(reply)
                        if state.get("confirmation_at"):
                            return booking_id
                        time.sleep(0.1)
                    raise RuntimeError("booking " + booking_id + " was not confirmed in 30s")
                started_utc = datetime.now(timezone.utc).isoformat()
                started = time.monotonic()
                max_backlog = 0
                max_age = 0.0
                with ThreadPoolExecutor(max_workers=5) as pool:
                    futures = [pool.submit(book_and_wait, i) for i in range(30)]
                    while not all(future.done() for future in futures):
                        groups = command(stream, "XINFO", "GROUPS", "tickets:confirm:v1")
                        selected = next(dict(zip(row[::2], row[1::2])) for row in groups
                                        if dict(zip(row[::2], row[1::2])).get("name") == "tickets-confirmers")
                        pending = command(stream, "XPENDING", "tickets:confirm:v1", "tickets-confirmers")
                        lag = selected.get("lag")
                        if lag is None:
                            raise RuntimeError("Redis did not provide group lag")
                        max_backlog = max(max_backlog, lag + pending[0])
                        oldest_ids = []
                        if lag:
                            unseen = command(stream, "XRANGE", "tickets:confirm:v1",
                                             "(" + selected["last-delivered-id"], "+", "COUNT", "1")
                            if unseen:
                                oldest_ids.append(unseen[0][0])
                        if pending[0]:
                            oldest_ids.append(pending[1])
                        if oldest_ids:
                            age = (int(time.time() * 1000) - int(min(oldest_ids).split("-", 1)[0])) / 1000
                            max_age = max(max_age, age)
                        time.sleep(0.05)
                    confirmed = [future.result() for future in futures]
                duration = time.monotonic() - started
                print("window_start_utc=" + started_utc)
                print("window_end_utc=" + datetime.now(timezone.utc).isoformat())
                print("event_id=" + event_id)
                print("bookings_created=" + str(len(confirmed)))
                print("bookings_confirmed=" + str(len(confirmed)))
                print("duration_seconds=" + f"{duration:.3f}")
                print("confirmation_rate_per_second=" + f"{len(confirmed) / duration:.3f}")
                print("sampled_backlog_max=" + str(max_backlog))
                print("sampled_oldest_waiting_age_max_seconds=" + f"{max_age:.3f}")
            else:
                raise RuntimeError("Unknown mode")
'''


def main():
    arguments = sys.argv[1:]
    duplicate = len(arguments) == 2 and arguments[0] == "--duplicate-booking"
    if arguments not in ([], ["--demo-stream"], ["--go-demo"], ["--missing-booking-lab"], ["--queue-snapshot"], ["--control-load"]) and not duplicate:
        sys.exit("Usage: python3 scripts/check-staging-redis.py [--demo-stream|--go-demo|--duplicate-booking UUID|--missing-booking-lab|--queue-snapshot|--control-load]")
    booking_id = str(uuid.uuid4()) if arguments == ["--missing-booking-lab"] else ""
    if duplicate:
        try:
            booking_id = str(uuid.UUID(arguments[1]))
        except ValueError:
            sys.exit("booking mode requires a valid UUID")
    mode = ("duplicate" if duplicate else "missing_booking" if arguments == ["--missing-booking-lab"]
            else "queue_snapshot" if arguments == ["--queue-snapshot"]
            else "control_load" if arguments == ["--control-load"]
            else "demo" if arguments else "check")
    credentials = ROOT / ".terraform-credentials.json"
    try:
        with credentials.open() as stream:
            password = json.load(stream)["STAGING_REDIS_PASSWORD"]
    except (OSError, KeyError, json.JSONDecodeError) as error:
        sys.exit(f"Cannot read local Redis credentials: {type(error).__name__}")

    output = subprocess.run(
        [str(ROOT / "scripts/terraform"), "--environment", "staging-redis",
         "output", "-json", "staging_redis_connections"],
        cwd=ROOT, capture_output=True, text=True, check=True,
    )
    host = json.loads(output.stdout)["master"]
    if arguments == ["--go-demo"]:
        with tempfile.TemporaryDirectory(prefix="tickets-go-redis-lab-") as temp_dir:
            binary = Path(temp_dir) / "queue-lab"
            subprocess.run(
                ["go", "build", "-o", str(binary), "./queue_lab"],
                cwd=ROOT / "app", env={**os.environ,
                                      "GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0",
                                      "GOCACHE": str(Path(temp_dir) / "go-cache")},
                check=True,
            )
            remote_binary = "/tmp/tickets-week17-queue-lab"
            subprocess.run(["scp", "-q", str(binary), f"{SSH_HOST}:{remote_binary}"], check=True)
            try:
                result = subprocess.run(
                    ["ssh", "-o", "BatchMode=yes", SSH_HOST, remote_binary],
                    input=json.dumps({"addr": host + ":6380", "password": password,
                                      "ca_file": CA_PATH}) + "\n",
                    capture_output=True, text=True, timeout=40,
                )
            finally:
                subprocess.run(["ssh", "-o", "BatchMode=yes", SSH_HOST,
                                "rm -f " + remote_binary], check=True)
        if result.returncode:
            sys.exit("Go Redis lab failed: " + result.stderr.strip())
        print(result.stdout, end="")
        return
    result = subprocess.run(
        ["ssh", "-o", "BatchMode=yes", SSH_HOST, "python3 -c " + shlex.quote(REMOTE)],
        input=json.dumps({"host": host, "password": password, "ca_path": CA_PATH,
                          "mode": mode, "stream": "tickets:week17:lab:" + uuid.uuid4().hex,
                          "booking_id": booking_id}) + "\n",
        capture_output=True, text=True, timeout=90,
    )
    if result.returncode:
        sys.exit("Redis check failed: " + result.stderr.strip())
    print(result.stdout, end="")


if __name__ == "__main__":
    main()
