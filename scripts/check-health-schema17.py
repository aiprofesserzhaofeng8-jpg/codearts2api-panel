"""Use the schema-17 storage implementation at the plan baseline to replay new usage."""
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

root = Path(__file__).resolve().parents[1]
go = os.environ.get("CODEARTS_GO_BIN", "go")
baseline = "5a70ca1"  # Source snapshot of v0.5.6-local.20261205224616.
writer = """
func TestWriteHealthFixture(t *testing.T) {
 s,err:=Open(os.Getenv("HEALTH_FIXTURE"));if err!=nil{t.Fatal(err)}
 first:=LogEntry{RequestID:"snapshot",GroupID:"G1",Status:200}
 if err=s.Record(first,0);err!=nil{t.Fatal(err)}
 if err=s.Save();err!=nil{t.Fatal(err)}
 if err=s.Record(LogEntry{RequestID:"journal",GroupID:"G2",ClientRejected:true,Status:400},0);err!=nil{t.Fatal(err)}
}
"""
reader = """
func TestReadHealthFixture(t *testing.T) {
 s,err:=Open(os.Getenv("HEALTH_FIXTURE"));if err!=nil{t.Fatal(err)}
 records:=s.UsageSnapshot()
 if len(records)!=2 || records[0].RequestID!="snapshot" || records[0].Status!=200 ||
 records[1].RequestID!="journal" || records[1].Status!=400 {t.Fatalf("legacy replay: %+v",records)}
}
"""
header = 'package storage\nimport ("os";"testing")\n'
with tempfile.TemporaryDirectory(prefix="health-schema17-") as tmp:
    temp = Path(tmp)
    state = temp / "fixture.json"
    env = {**os.environ, "HEALTH_FIXTURE": str(state)}
    src = temp / "write_test.go"
    src.write_text(header + writer)
    overlay = temp / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(root / "backend/internal/storage/health_fixture_test.go"): str(src)}}))
    subprocess.run([go, "test", "-overlay", str(overlay), "./internal/storage", "-run", "^TestWriteHealthFixture$", "-count=1"], cwd=root / "backend", env=env, check=True)
    assert json.loads(state.read_text())["usage_records"][0]["group_id"] == "G1"
    assert json.loads(Path(str(state)+".usage.jsonl").read_text())["entry"]["group_id"] == "G2"
    archive = subprocess.check_output(["git", "archive", baseline, "backend"], cwd=root)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
        tar.extractall(temp, filter="data")
    (temp / "backend/internal/storage/health_fixture_test.go").write_text(header + reader)
    subprocess.run([go, "test", "./internal/storage", "-run", "^TestReadHealthFixture$", "-count=1"], cwd=temp / "backend", env=env, check=True)
