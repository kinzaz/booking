#!/usr/bin/env python3
"""Read-only TLS/Redis check through the first staging VM; never print secrets."""

import json
from pathlib import Path
import shlex
import subprocess
import sys


ROOT = Path(__file__).resolve().parent.parent
CA_PATH = "/opt/tickets-staging/selectel-dbaas-ca.pem"
SSH_HOST = "root@178.72.184.147"

REMOTE = r'''
import json
import socket
import ssl
import sys

params = json.loads(sys.stdin.readline())
host = params["host"]
password = params["password"]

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
            for setting in ("maxmemory-policy", "maxmemory"):
                try:
                    result = command(stream, "CONFIG", "GET", setting)
                    print(setting + "=" + str(result[1]))
                except RuntimeError as error:
                    print(setting + " unavailable: " + str(error))
'''


def main():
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
    result = subprocess.run(
        ["ssh", "-o", "BatchMode=yes", SSH_HOST, "python3 -c " + shlex.quote(REMOTE)],
        input=json.dumps({"host": host, "password": password, "ca_path": CA_PATH}) + "\n",
        capture_output=True, text=True, timeout=30,
    )
    if result.returncode:
        sys.exit("Redis check failed: " + result.stderr.strip())
    print(result.stdout, end="")


if __name__ == "__main__":
    main()
