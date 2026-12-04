#!/usr/bin/env python3
"""Offline positive and negative OCI evidence tests with synthetic manifests only."""
import hashlib
import io
import json
import pathlib
import subprocess
import sys
import tarfile
import tempfile
import time

script = pathlib.Path(__file__).with_name("native-oci.py")
commit, tree, web = "a" * 40, "b" * 40, "c" * 64
version = "0.2.27-candidate." + commit
image_type = "application/vnd.oci.image.manifest.v1+json"


def fixture(root, arch):
    directory = root / ("native-" + arch)
    directory.mkdir()
    store = {}

    def blob(value, media_type=image_type):
        body = json.dumps(value).encode()
        digest = hashlib.sha256(body).hexdigest()
        store["blobs/sha256/" + digest] = body
        return {"mediaType": media_type, "digest": "sha256:" + digest, "size": len(body)}

    labels = {"org.opencontainers.image.revision": commit, "org.opencontainers.image.version": version}
    config = blob({"os": "linux", "architecture": arch, "config": {"Labels": labels}})
    business = blob({"schemaVersion": 2, "annotations": labels, "config": config, "layers": []})
    business["platform"] = {"os": "linux", "architecture": arch}
    subjects = [{"digest": {"sha256": business["digest"].split(":")[1]}}]
    statements = [blob({"predicateType": p, "subject": subjects}, "application/vnd.in-toto+json")
                  for p in ("https://slsa.dev/provenance/v1", "https://spdx.dev/Document")]
    attest = blob({"schemaVersion": 2, "config": config, "layers": statements})
    attest["platform"] = {"os": "unknown", "architecture": "unknown"}
    attest["annotations"] = {"vnd.docker.reference.type": "attestation-manifest",
                            "vnd.docker.reference.digest": business["digest"]}
    store["index.json"] = json.dumps({"schemaVersion": 2, "manifests": [business, attest]}).encode()
    archive = directory / "image.oci.tar"
    with tarfile.open(archive, "w") as tar:
        for name, body in store.items():
            description = tarfile.TarInfo(name)
            description.size = len(body)
            tar.addfile(description, io.BytesIO(body))
    report = {
        "commit": commit, "tree": tree, "version": version, "run": "123", "attempt": "1", "webSha256": web,
        "arch": arch, "digest": business["digest"], "scanDigest": business["digest"], "smokeDigest": business["digest"],
        "verifiedAt": int(time.time()), "archiveSha256": hashlib.sha256(archive.read_bytes()).hexdigest()
    }
    evidence = directory / "evidence.json"
    evidence.write_text(json.dumps(report))
    return evidence, report


with tempfile.TemporaryDirectory() as scratch:
    root = pathlib.Path(scratch)
    source = root / "proof"
    source.mkdir()
    fixture(source, "amd64")
    evidence, seal = fixture(source, "arm64")

    def evaluate(name, success):
        target = root / name
        result = subprocess.run([sys.executable, str(script), "rehearse", "--source", str(source), "--out", str(target),
                                 "--commit", commit, "--tree", tree, "--version", version, "--run", "123",
                                 "--attempt", "1", "--web-sha", web], text=True, capture_output=True)
        if success:
            assert result.returncode == 0, result.stderr
            manifest = json.loads((target / "index.json").read_text())
            assert [d["platform"]["architecture"] for d in manifest["manifests"] if d["platform"]["os"] == "linux"] == ["amd64", "arm64"]
        else:
            assert result.returncode != 0 and not target.exists(), name
        print(name, "passed")

    evaluate("valid-pair", True)
    for name, field, value in (
        ("wrong-tree", "tree", "d" * 40),
        ("changed-archive", "archiveSha256", "d" * 64),
        ("wrong-manifest", "digest", "sha256:" + "d" * 64),
        ("absent-scan", "scanDigest", ""),
        ("absent-smoke", "smokeDigest", ""),
        ("stale", "verifiedAt", 1),
        ("wrong-workflow-attempt", "attempt", "2"),
    ):
        evidence.write_text(json.dumps({**seal, field: value}))
        evaluate(name, False)
    evidence.unlink()
    evaluate("missing-arm64", False)
