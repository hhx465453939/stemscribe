"""AC-01 / AC-02 verification: sentence splitting vs unlimited line length.

Usage:
    python scripts/verify-lines.py http://127.0.0.1:PORT --dir <media-dir>

The media directory can also be supplied with STEMSCRIBE_MEDIA_DIR. Keeping it a
parameter (instead of a hard-coded drive) is deliberate: this repo is public, and
a path from the author's machine is both useless to readers and a privacy leak.
"""
import argparse
import glob
import json
import os
import statistics
import tempfile
import time
import urllib.request


def post(base, path, payload):
    req = urllib.request.Request(
        base + path,
        data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
        headers={"Content-Type": "application/json; charset=utf-8"},
        method="POST",
    )
    with urllib.request.urlopen(req) as resp:
        return json.loads(resp.read().decode("utf-8"))


def get(base, path):
    with urllib.request.urlopen(base + path) as resp:
        return json.loads(resp.read().decode("utf-8"))


def run(base, video, out_dir, max_len):
    params = {"input_language": "zh"}
    if max_len is not None:
        params["max_len"] = str(max_len)
        params["split_on_word"] = "true"
    post(base, "/api/queue", {"inputs": [video], "output_dir": out_dir, "params": params})
    deadline = time.time() + 900
    while time.time() < deadline:
        time.sleep(6)
        items = get(base, "/api/queue")["items"]
        if not items:
            continue
        last = items[-1]
        if last["state"] in ("done", "failed"):
            return last
    raise SystemExit("timeout waiting for run")


def widths(bundle_dir):
    rows = []
    with open(os.path.join(bundle_dir, "text", "transcript.md"), encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line.startswith("["):
                continue
            text = line.split("]", 1)[1].strip()
            if text:
                rows.append(len(text))
    return rows


def main():
    parser = argparse.ArgumentParser(description="Measure transcript line widths")
    parser.add_argument("base", help="base URL of the running UI, e.g. http://127.0.0.1:PORT")
    parser.add_argument(
        "--dir",
        default=os.environ.get("STEMSCRIBE_MEDIA_DIR", ""),
        help="directory containing the *40k* media folder (or STEMSCRIBE_MEDIA_DIR)",
    )
    args = parser.parse_args()

    base = args.base.rstrip("/")
    media = args.dir.strip()
    if not media:
        parser.error("--dir (or STEMSCRIBE_MEDIA_DIR) is required")

    videos = sorted(glob.glob(os.path.join(media, "*40k*", "*.mp4")))
    if not videos:
        raise SystemExit(f"no video found under {os.path.join(media, '*40k*')}")
    video = videos[0]
    out_root = tempfile.mkdtemp(prefix="stemscribe-verify-")

    for label, max_len, name in (("max_len=30", 30, "max30"), ("max_len=0", 0, "max0")):
        item = run(base, video, os.path.join(out_root, name), max_len)
        print(f"{label}: state={item['state']} segments={item['segments']} msg={item['message'][:120]}")
        if item["state"] == "done":
            w = widths(item["artifact_dir"])
            print(
                f"  lines={len(w)} median={statistics.median(w):.0f} chars "
                f"p90={sorted(w)[int(len(w) * 0.9)]} max={max(w)}"
            )


if __name__ == "__main__":
    main()
