"""Cross-save within each schema, then exercise one-way search journal migration."""
import argparse
from copy import deepcopy
from datetime import datetime, timedelta, timezone
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
from http.server import BaseHTTPRequestHandler, HTTPServer
from threading import Thread

ROOT = Path(__file__).resolve().parents[1]
BACKEND = ROOT / "backend"
STORE = BACKEND / "internal/storage"
FIXTURE = STORE / "testdata/credit_compat"


def check(condition, message):
    if not condition:
        raise AssertionError(message)


def build(temp, ref=None):
    name = ref or "candidate"
    backend = BACKEND
    if ref:
        source = temp / ("src-" + ref)
        archive = subprocess.check_output(["git", "archive", ref, "backend"], cwd=ROOT)
        with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
            tar.extractall(source, filter="data")
        backend = source / "backend"
    fixture = backend / "internal/storage/c1_fixture_test.go"
    spec = temp / (name + ".json")
    spec.write_text(json.dumps({"Replace": {str(fixture): str(FIXTURE / "fixture_test.go")}}))
    binary = temp / name
    subprocess.run([os.getenv("CODEARTS_GO_BIN", "go"), "test", "-race", "-c", "-overlay",
                    spec, "-o", binary, "./internal/storage"], cwd=backend, check=True)
    return binary


def run(binary, directory, action):
    env = dict(os.environ, C1_ACTION=action, GORACE="atexit_sleep_ms=0")
    result = subprocess.run([binary, "-test.run=^TestCreditCompatibility$"], cwd=directory,
                            env=env, stdout=subprocess.PIPE, text=True)
    check(result.returncode == 0, f"{binary.name} {action}: {result.stdout}")


def load(directory):
    return json.loads((directory / "state.json").read_bytes())


def write(directory, state):
    (directory / "state.json").write_text(json.dumps(state, allow_nan=False))


def external(state):
    return next(a for a in state["accounts"] if a["id"] == "external")


def compare(directory, expected):
    actual = load(directory)
    # Go formats UTC as Z and trims trailing fractional zeros. Compare instants.
    if "credit_snapshot" in external(actual) and "credit_snapshot" in external(expected):
        expected = deepcopy(expected)
        for state in (actual, expected):
            credit = external(state)["credit_snapshot"]
            credit["observed_at"] = datetime.fromisoformat(credit["observed_at"].replace("Z", "+00:00"))
    if actual != expected:
        diff = [k for k in actual.keys() | expected.keys()
                if k not in expected or k not in actual or actual[k] != expected[k]]
        a = external(actual).get("credit_snapshot", {})
        b = external(expected).get("credit_snapshot", {})
        fields = [k for k in a.keys() | b.keys() if a.get(k) != b.get(k)]
        raise AssertionError(f"{directory.name}: changed fields: {diff}, snapshot fields: {fields}")


def snapshot(now):
    return dict(format=1, account_id="external", provider="teleagent", scope="cn",
                observed_at=now.isoformat(), credit=dict(available=True, kind="credits",
                unit="credits", windows=[dict(id="balance", unit="credits", remaining=0)]))


def exercise(temp, old, new, version):
    temp.mkdir()
    data = temp / "data"
    data.mkdir()
    run(old, data, "seed")
    run(old, data, "save")
    check(load(data)["version"] == version, "wrong reference schema")
    now = datetime.now(timezone.utc)
    for model in (False, True):
        snap = snapshot(now)
        if model:
            snap["credit"]["windows"][0]["remaining"] = 120
            run(old, data, "model")
        base = load(data)
        check(("model_snapshot" in external(base)) == model, "model fixture missing")
        check(external(base)["provider_credentials"] == {"generation": 1}, "missing credential")
        run(new, data, "save")
        compare(data, base)
        with_credit = deepcopy(base)
        external(with_credit)["credit_snapshot"] = snap
        write(data, with_credit)
        for binary, expected in [(new, with_credit), (new, with_credit),
                                 (old, base), (new, base)]:
            run(binary, data, "save")
            compare(data, expected)
        print(f"PASS cross-save, model_snapshot={model}")

    invalid = [
        None, "broken", dict(snap, format=2), dict(snap, account_id="native"),
        dict(snap, provider="other"), dict(snap, scope="other"),
        snapshot(now - timedelta(hours=25)), snapshot(now + timedelta(hours=1)),
        dict(snap, credit={"available": False}), dict(snap, padding="x" * 8192),
    ]
    missing = deepcopy(snap)
    del missing["credit"]["windows"][0]["remaining"]
    invalid.append(missing)
    for bad in invalid:
        bad_state = deepcopy(base)
        external(bad_state)["credit_snapshot"] = bad
        for binary in (old, new):
            write(data, bad_state)
            run(binary, data, "save")
            compare(data, base)
    for broken in (dict(base, version=version+1), dict(base, credit_snapshot=snap)):
        write(data, broken)
        for binary in (old, new):
            run(binary, data, "reject")
            compare(data, broken)
    print(f"PASS {len(invalid)} invalid snapshots; future schema and unknown root rejected")

    for binary in (old, new):
        write(data, with_credit)
        run(binary, data, "replace")
        replaced = deepcopy(base)
        external(replaced)["provider_credentials"] = {"generation": 2}
        compare(data, replaced)
        run(new, data, "save")
        compare(data, replaced)
    print("PASS same-ID replacement")

    write(data, with_credit)
    run(new, data, "journal")
    compare(data, with_credit)
    journal = "state.json.usage.jsonl"
    check((data / journal).stat().st_size > 0, "missing pending journal entry")
    archive = temp / "backup.tar.gz"
    ctl = [sys.executable, ROOT / "deploy/panelctl.py"]
    subprocess.run([*ctl, "backup", "--offline", "--data-dir", data, "--archive", archive],
                   check=True, stdout=subprocess.DEVNULL)
    # Reference: replay the same pending bytes on the original with no credit field.
    write(data, base)
    run(old, data, "open")
    settled = load(data)
    for field in ("accounts", "groups", "external_search"):
        check(settled[field] == base[field], f"control replay changed {field}")
    check(settled["usage_sequence"] == 2 and len(settled["usage_records"]) == 2,
          "reference did not replay the second settlement")
    for binary in (old, new):
        restored = temp / ("restore-" + binary.name)
        subprocess.run([*ctl, "restore", "--archive", archive, "--target", restored],
                       check=True, stdout=subprocess.DEVNULL)
        compare(restored, with_credit)
        check((restored / journal).stat().st_size > 0, "restore lost pending journal")
        expected = deepcopy(settled)
        if binary == new:
            external(expected)["credit_snapshot"] = snap
        for action in ("open", "save", "open"):
            run(binary, restored, action)
            compare(restored, expected)
    print("PASS panelctl offline backup/restore, startup checkpoint and exactly-once settlement")


class Health(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'{"service":"codearts2api-panel","status":"ok"}')

    def log_message(self, *args):
        pass


def package_check(work, archive, legacy, candidate):
    sys.path.insert(0, str(ROOT / "deploy"))
    import panelctl

    pkg = work / "package"
    checksum = Path(str(archive) + ".sha256").read_text().split()[0]
    panelctl.unpack(archive, pkg, "release", checksum)
    meta = panelctl.check_release(pkg)
    check(meta["schema"] == 18 and {"from": 17, "to": 18} in meta["state_migrations"],
          "missing migration declaration")
    check(not meta["source"]["dirty"], "package built from dirty tree")
    print("Testing", meta["version"], meta["source"]["commit"])
    exe = pkg / "codearts2api-panel"
    ctl = [sys.executable, "-I", pkg / "panelctl.py"]

    def contents(folder):
        return {p.name: p.read_bytes() for p in folder.iterdir() if p.is_file()}

    src, data = work / "source17", work / "candidate18"
    src.mkdir(mode=0o700)
    run(legacy, src, "seed")
    run(legacy, src, "model")
    original = load(src)
    external(original)["credit_snapshot"] = snapshot(datetime.now(timezone.utc))
    write(src, original)
    run(legacy, src, "save")
    before = contents(src)
    panelctl.model_migration_precheck(exe, src / "state.json", 17, 18)
    panelctl.model_migration_copy(exe, src, data, 18)
    check(contents(src) == before, "source changed during migration")
    expected = load(data)
    instance = expected["search_instance"]
    check(instance and expected["search_journal_enabled"] and expected["search_sequence"] == 0,
          "missing initial checkpoint")
    compare(data, dict(load(src), version=18, search_sequence=0, search_instance=instance,
                       search_journal_enabled=True))
    run(legacy, data, "reject")
    compare(data, expected)
    run(candidate, data, "both")
    compare(data, expected)
    raw = contents(data)
    journal = "state.json.search.jsonl"
    lines = [json.loads(line) for line in raw[journal].splitlines()]
    check([(r["sequence"], r["op"]) for r in lines[1:]] ==
          [(1, "reserve"), (2, "refund"), (3, "reserve")], "wrong search operations")
    check(raw["state.json.usage.jsonl"], "missing settlement")
    panelctl.model_migration_precheck(exe, data / "state.json", 18, 18)
    backup = work / "dual.tar.gz"
    subprocess.run([*ctl, "backup", "--offline", "--data-dir", data, "--archive", backup],
                   check=True, stdout=subprocess.DEVNULL)
    check(contents(data) == raw, "preflight or backup rewrote data")
    restored = work / "restored"
    subprocess.run([*ctl, "restore", "--archive", backup, "--target", restored], check=True)
    check(contents(restored) == raw, "restore not byte-identical")

    # Keep the health probe away from any installed service.
    with HTTPServer(("127.0.0.1", 0), Health) as server:
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            for bad in (b"", raw[journal].replace(instance.encode(), b"other"), raw[journal]):
                (restored / journal).write_bytes(bad)
                result = subprocess.run([*ctl, "doctor", "--data-dir", restored, "--url",
                                         f"http://127.0.0.1:{server.server_port}"], capture_output=True)
                valid = bad == raw[journal]
                report = json.loads(result.stdout)
                check(report["status"] == "running" and report["schema"] == 18 and
                      bool(report["findings"]) != valid and result.returncode == int(not valid), "doctor")
                check((restored / journal).read_bytes() == bad, "doctor changed journal")
        finally:
            server.shutdown()
            thread.join()
    recovered = work / "replayed"
    panelctl.model_migration_copy(exe, restored, recovered, 18)
    check(contents(restored) == raw, "offline copy modified restored input")
    state = load(recovered)
    check(state["search_sequence"] == 3 and state["search_instance"] == instance and
          state["external_search"]["services"][0]["quota_used"] == 38, "search replay")
    check(state["usage_sequence"] == 2 and len(state["usage_records"]) == 2, "usage replay")
    for key in ("groups", "accounts"):
        check(state[key] == expected[key], "replay changed " + key)
    for _ in range(2):
        run(candidate, recovered, "settled")
        compare(recovered, state)
    print("PASS packaged 17 -> 18, old reader refused, doctor, backup/restore, dual replay twice")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--release", type=Path, help="Trusted local Linux package and adjacent .sha256")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="c1-credit-") as tmp:
        work = Path(tmp)
        legacy, candidate = build(work, "eaf6653"), build(work)
        exercise(work / "17", build(work, "22bdbde"), legacy, 17)
        exercise(work / "18", build(work, "c992527"), candidate, 18)
        if args.release:
            package_check(work, args.release, legacy, candidate)
