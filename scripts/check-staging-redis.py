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
import json
import socket
import ssl
import sys
from urllib.request import urlopen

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
            else:
                raise RuntimeError("Unknown mode")
'''


def main():
    arguments = sys.argv[1:]
    duplicate = len(arguments) == 2 and arguments[0] == "--duplicate-booking"
    if arguments not in ([], ["--demo-stream"], ["--go-demo"]) and not duplicate:
        sys.exit("Usage: python3 scripts/check-staging-redis.py [--demo-stream|--go-demo|--duplicate-booking UUID]")
    booking_id = ""
    if duplicate:
        try:
            booking_id = str(uuid.UUID(arguments[1]))
        except ValueError:
            sys.exit("--duplicate-booking requires a valid UUID")
    mode = "duplicate" if duplicate else ("demo" if arguments else "check")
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
        capture_output=True, text=True, timeout=30,
    )
    if result.returncode:
        sys.exit("Redis check failed: " + result.stderr.strip())
    print(result.stdout, end="")


if __name__ == "__main__":
    main()
