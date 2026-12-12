"""C1: compare unmodified schema 17 and a test-only nested credit snapshot codec."""
from copy import deepcopy
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
BACKEND = ROOT / "backend"
STORE = BACKEND / "internal/storage"
FIXTURE = STORE / "testdata/credit_compat"


def check(condition, message):
    if not condition:
        raise AssertionError(message)


def build(temp, candidate):
    name = "candidate" if candidate else "original"
    overlay = {"c1_fixture_test.go": FIXTURE / "fixture_test.go"}

    def adapt(filename, edits):
        source = (STORE / filename).read_text()
        for before, after in edits:
            check(source.count(before) == 1, f"review C1 overlay for changed {filename}")
            source = source.replace(before, after)
        overlay[filename] = temp / filename
        overlay[filename].write_text(source)

    if candidate:
        # Test only the two wire shapes; leave Open, Save and transactions intact.
        overlay["c1_candidate.go"] = FIXTURE / "candidate.go"
        adapt("store.go", [
            ("type State struct {", "type State struct {\nfixtureCredits map[*byte]json.RawMessage"),
        ])
        field = 'Credit json.RawMessage `json:"credit_snapshot,omitempty"`'
        adapt("account_codec.go", [
            ("type accountJSON struct {", "type accountJSON struct {\n" + field),
            ("type record struct {", "type record struct {\n" + field),
            ("if len(s.accountModelSnapshots)", "if len(s.fixtureCredits) == 0 && len(s.accountModelSnapshots)"),
            ("&record{Account: a,", "&record{Credit: s.fixtureCredits[a.Incarnation], Account: a,"),
            ("record.Account.Incarnation = new(byte)", "record.Account.Incarnation = new(byte)\ns.loadFixtureCredit(record)"),
        ])
    spec = temp / (name + ".json")
    spec.write_text(json.dumps({"Replace": {str(STORE / k): str(v) for k, v in overlay.items()}}))
    binary = temp / name
    subprocess.run([os.getenv("CODEARTS_GO_BIN", "go"), "test", "-race", "-c", "-overlay",
                    spec, "-o", binary, "./internal/storage"], cwd=BACKEND, check=True)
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
    # Report differing keys, never credential or ledger contents.
    diff = [k for k in actual.keys() | expected.keys()
            if k not in expected or k not in actual or actual[k] != expected[k]]
    check(not diff, f"{directory.name}: changed fields: {sorted(diff)}")


def snapshot(now):
    return dict(format=1, account_id="external", provider="teleagent", scope="cn",
                observed_at=now.isoformat(), credit=dict(available=True, kind="credits",
                unit="credits", windows=[dict(id="balance", unit="credits", remaining=0)]))


def exercise(temp, old, new):
    data = temp / "data"
    data.mkdir()
    run(old, data, "seed")
    run(old, data, "save")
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
    for broken in (dict(base, version=18), dict(base, credit_snapshot=snap)):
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


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="c1-credit-") as tmp:
        work = Path(tmp)
        exercise(work, build(work, False), build(work, True))
