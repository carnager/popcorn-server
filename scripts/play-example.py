"""Minimal direct-play client using the documented popcornd API."""
import getpass
import json
import subprocess
import tempfile
from pathlib import Path
import sys
import urllib.request

base = sys.argv[1].rstrip("/") + "/api/v1"
headers = {"Content-Type": "application/json"}


def api(path, body=None, method=None):
    data = json.dumps(body).encode() if body is not None else None
    request = urllib.request.Request(base + path, data, headers, method=method)
    with urllib.request.urlopen(request, timeout=30) as response:
        return json.loads(response.read() or b"null")


session = api("/auth/login", {"username": input("Username "), "password": getpass.getpass()})
headers["Authorization"] = "Bearer " + session["token"]
try:
    items = api("/items?limit=50")
    for item in items:
        print(item["id"], item["title"])
    path = "/items/" + str(int(input("Item ID ")))
    start = api(path + "/progress")["positionMs"] / 1000
    # Keep the bearer out of the command line and process list.
    with tempfile.TemporaryDirectory() as tmp:
        config = Path(tmp, "mpv.conf")
        config.write_text('http-header-fields="Authorization: ' + headers["Authorization"] + '"\n')
        with subprocess.Popen(
            ["mpv", "--no-config", "--include=" + str(config), "--ytdl=no",
             "--no-input-terminal", "--term-status-msg=POS ${=time-pos}",
             "--start=" + str(start), "--", base + path + "/stream"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
        ) as player:
            saved = start
            position = start
            for line in player.stdout:
                if not line.startswith("POS "):
                    continue
                try:
                    position = float(line.split()[1])
                except (ValueError, IndexError):
                    continue
                if abs(position - saved) >= 20:
                    api(path + "/progress", {"positionMs": int(position * 1000)}, "PUT")
                    saved = position
            if position != start:
                api(path + "/progress", {"positionMs": int(position * 1000)}, "PUT")
finally:
    api("/auth/logout", method="POST")
