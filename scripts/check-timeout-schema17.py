"""Verify the previous production binary can open timeout settings written by the new store."""
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

root = Path(__file__).resolve().parents[1]
go = os.environ.get("CODEARTS_GO_BIN", "go")
baseline = "cd90e68"  # Source snapshot of v0.5.6-local.20261206182902.
writer = """
func TestWriteTimeoutFixture(t *testing.T) {
 s,err:=Open(os.Getenv("TIMEOUT_FIXTURE"));if err!=nil{t.Fatal(err)}
 if err=s.UpdateSettingsAndSave(func(c *Settings){c.RequestTimeout=4321;c.RequestTimeoutUnlimited=true;c.StreamIdleTimeout=33;c.StreamKeepalive=0});err!=nil{t.Fatal(err)}

}
"""
reader = """
func TestReadTimeoutFixture(t *testing.T) {
 s,err:=Open(os.Getenv("TIMEOUT_FIXTURE"));if err!=nil{t.Fatal(err)}
 if s.Settings().RequestTimeout!=4321 {t.Fatal("request timeout changed")}

}
"""
header = 'package storage\nimport ("os";"testing")\n'
with tempfile.TemporaryDirectory(prefix="timeout-schema17-") as tmp:
    temp = Path(tmp)
    state = temp / "fixture.json"
    env = {**os.environ, "TIMEOUT_FIXTURE": str(state)}
    src = temp / "write_test.go"
    src.write_text(header + writer)
    overlay = temp / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(root / "backend/internal/storage/timeout_fixture_test.go"): str(src)}}))
    subprocess.run([go, "test", "-overlay", str(overlay), "./internal/storage", "-run", "^TestWriteTimeoutFixture$", "-count=1"], cwd=root / "backend", env=env, check=True)
    snapshot = json.loads(state.read_text())
    settings = snapshot["settings"]
    assert snapshot["version"] == 17 and settings["request_timeout_unlimited"] is True
    assert settings["stream_idle_timeout_sec"] == 33 and settings["stream_keepalive_sec"] == 0
    archive = subprocess.check_output(["git", "archive", baseline, "backend"], cwd=root)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
        tar.extractall(temp, filter="data")
    (temp / "backend/internal/storage/timeout_fixture_test.go").write_text(header + reader)
    subprocess.run([go, "test", "./internal/storage", "-run", "^TestReadTimeoutFixture$", "-count=1"], cwd=temp / "backend", env=env, check=True)
