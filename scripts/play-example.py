"""Small direct-play client for popcornd. Requires Python 3 and mpv on Unix."""
import argparse
import getpass
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request

parser = argparse.ArgumentParser()
parser.add_argument("server")
parser.add_argument("--stop-after", type=int, help="stop after this many seconds")
parser.add_argument("--headless", action="store_true", help="decode without video or sound")
args = parser.parse_args()
base = args.server.rstrip("/") + "/api/v1"
headers = {"Content-Type": "application/json"}


def api(path, body=None, method=None):
    data = json.dumps(body).encode() if body is not None else None
    request = urllib.request.Request(base + path, data, headers, method=method)
    with urllib.request.urlopen(request, timeout=30) as response:
        return json.loads(response.read() or b"null")


def play(path, start, directory):
    # Keep the bearer out of the command line and process list.
    config = directory / "mpv.conf"
    config.write_text('http-header-fields="Authorization: ' + headers["Authorization"] + '"\n')
    ipc = str(directory / "player.sock")
    options = ["--vo=null", "--ao=null"] if args.headless else []
    if args.stop_after:
        options.append("--length=" + str(args.stop_after))
    player = subprocess.Popen([
        "mpv", "--no-config", "--include=" + str(config), "--ytdl=no",
        "--no-terminal", "--input-ipc-server=" + ipc, "--start=" + str(start),
        *options, "--", base + path + "/stream",
    ])
    position, continuous, last_report = start, 0.0, 0.0

    def report(state):
        return api(path + "/progress", {
            "positionMs": int(position * 1000), "continuousMs": int(continuous * 1000),
            "state": state,
        }, "PUT")

    try:
        with socket.socket(socket.AF_UNIX) as sock:
            deadline = time.monotonic() + 10
            while True:
                try:
                    sock.connect(ipc)
                    break
                except (FileNotFoundError, ConnectionRefusedError):
                    if player.poll() is not None or time.monotonic() >= deadline:
                        raise RuntimeError("mpv did not start")
                    time.sleep(0.05)
            sock.sendall(b'{"command":["observe_property",1,"time-pos"]}\n')
            last = time.monotonic()
            with sock.makefile("rb") as events:
                for line in events:
                    msg = json.loads(line)
                    if msg.get("event") == "seek":
                        continuous = last_report = 0.0
                        last = time.monotonic()
                    if msg.get("name") != "time-pos" or msg.get("data") is None:
                        continue
                    now = time.monotonic()
                    delta = msg["data"] - position
                    # Count playback only. A discontinuity starts a fresh interval.
                    if delta < 0 or delta > now - last + 0.5:
                        continuous = last_report = 0.0
                    else:
                        continuous += delta
                    last, position = now, msg["data"]
                    if continuous - last_report >= 20:
                        report("playing")
                        last_report = continuous
        if player.wait(timeout=5):
            raise RuntimeError("mpv failed to play this item")
    finally:
        if player.poll() is None:
            player.terminate()
            player.wait()
        if continuous > 0:
            saved = report("stopped")
            print("Saved position (ms)", saved["positionMs"])


username = input("Username ")
password = getpass.getpass() if sys.stdin.isatty() else sys.stdin.readline().rstrip("\r\n")
session = api("/auth/login", {"username": username, "password": password})
del password
headers["Authorization"] = "Bearer " + session["token"]
try:
    for item in api("/items?limit=50"):
        print(item["id"], item["title"])
    path = "/items/" + str(int(input("Item ID ")))
    start_ms = api(path + "/progress")["positionMs"]
    print("Starting position (ms)", start_ms)
    with tempfile.TemporaryDirectory() as tmp:
        play(path, start_ms / 1000, Path(tmp))
finally:
    api("/auth/logout", method="POST")
