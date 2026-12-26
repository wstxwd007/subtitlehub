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
index_type = "application/vnd.oci.image.index.v1+json"


def fixture(root, arch, nesting=0, fault=None):
    directory = root / ("native-" + arch)
    directory.mkdir()
    store = {}

    def blob(value, media_type=image_type):
        body = json.dumps(value).encode()
        digest = hashlib.sha256(body).hexdigest()
        store["blobs/sha256/" + digest] = body
        return {"mediaType": media_type, "digest": "sha256:" + digest, "size": len(body)}

    labels = {"org.opencontainers.image.revision": commit, "org.opencontainers.image.version": version}
    config = blob({"os": "linux", "architecture": "s390x" if fault == "config" else arch, "config": {"Labels": labels}})
    business = blob({"schemaVersion": 2, "annotations": labels, "config": config, "layers": []})
    business["platform"] = {"os": "linux", "architecture": "s390x" if fault == "platform" else arch}
    subjects = [{"digest": {"sha256": business["digest"].split(":")[1]}}]
    statements = [blob({"predicateType": p, "subject": (
                      [] if fault == "empty-subject" else
                      [{"digest": {"sha256": "e" * 64}}] if fault == "wrong-subject" else
                      [] if fault == "sbom-empty-subject" and p == "https://spdx.dev/Document" else
                      subjects)}, "application/vnd.in-toto+json")
                  for p in (("https://slsa.dev/provenance/v1",) if fault == "missing-sbom" else
                            ("https://slsa.dev/provenance/v1", "https://spdx.dev/Document"))]
    attest = blob({"schemaVersion": 2, "config": config, "layers": statements})
    attest["platform"] = {"os": "unknown", "architecture": "unknown"}
    attest["annotations"] = {"vnd.docker.reference.type": "attestation-manifest",
                            "vnd.docker.reference.digest": "sha256:" + "d" * 64 if fault == "attestation" else business["digest"]}
    entries = [business, attest]
    if fault == "duplicate":
        entries.append(business)
    for _ in range(nesting):
        wrapper = blob({"schemaVersion": 2, "mediaType": index_type, "manifests": entries}, index_type)
        entries = [wrapper]
    if fault == "wrapper-platform":
        wrapper["platform"] = {"os": "linux", "architecture": "s390x"}
    if fault == "wrapper-digest":
        name = "blobs/sha256/" + wrapper["digest"].split(":")[1]
        store[name] = bytes([store[name][0] ^ 1]) + store[name][1:]
    store["index.json"] = json.dumps({"schemaVersion": 2, "manifests": entries}).encode()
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


with tempfile.TemporaryDirectory() as scratch:
    root = pathlib.Path(scratch)
    common = ["--commit", commit, "--tree", tree, "--version", version,
              "--run", "123", "--attempt", "1", "--web-sha", web]
    for name, nesting, fault, expected in (
        ("flat", 0, None, None),
        ("nested", 1, None, None),
        ("double-nested", 2, None, None),
        ("wrong-wrapper-platform", 1, "wrapper-platform", "unexpected nested index platform"),
        ("tampered-wrapper", 1, "wrapper-digest", "OCI blob digest mismatch"),
        ("wrong-leaf-platform", 1, "platform", "unexpected native platform"),
        ("wrong-config-arch", 1, "config", "OCI config architecture mismatch"),
        ("duplicate-leaf", 1, "duplicate", "duplicate OCI descriptor"),
        ("missing-sbom", 1, "missing-sbom", "provenance and SBOM are required"),
        ("wrong-attestation-reference", 1, "attestation", "attestation references another image"),
        ("empty-subject", 1, "empty-subject", "attestation subject does not match native image"),
        ("wrong-subject", 1, "wrong-subject", "attestation subject does not match native image"),
        ("sbom-empty-subject", 1, "sbom-empty-subject", "attestation subject does not match native image"),
        ("excessive-nesting", 9, None, "OCI index nesting limit exceeded"),
    ):
        source = root / name
        source.mkdir()
        fixture(source, "amd64", nesting, fault)
        _, arm_seal = fixture(source, "arm64", nesting, fault)
        for arch in ("amd64", "arm64"):
            target = source / ("verified-" + arch)
            result = subprocess.run([sys.executable, str(script), "verify", "--source",
                                     str(source / ("native-" + arch) / "image.oci.tar"),
                                     "--out", str(target), "--arch", arch, *common], text=True, capture_output=True)
            if expected:
                assert result.returncode != 0 and expected in result.stderr and not target.exists(), result.stderr
            else:
                assert result.returncode == 0, result.stderr
                seal = json.loads((source / ("native-" + arch) / "evidence.json").read_text())
                identity = json.loads((target / "identity.json").read_text())
                index = json.loads((target / "index.json").read_text())
                assert identity["digest"] == seal["digest"] == index["manifests"][0]["digest"]
                assert len(index["manifests"]) == 1
            print(name + "-verify-" + arch, "passed")
        target = source / "merged"
        result = subprocess.run([sys.executable, str(script), "rehearse", "--source", str(source),
                                 "--out", str(target), *common], text=True, capture_output=True)
        if expected:
            assert result.returncode != 0 and expected in result.stderr and not target.exists(), result.stderr
        else:
            assert result.returncode == 0, result.stderr
            index = json.loads((target / "index.json").read_text())
            assert len(index["manifests"]) == 4
            assert [d["platform"]["architecture"] for d in index["manifests"] if d["platform"]["os"] == "linux"] == ["amd64", "arm64"]
            assert index["manifests"][2]["digest"] == arm_seal["digest"]
        print(name + "-rehearse", "passed")


with tempfile.TemporaryDirectory() as scratch:
    root = pathlib.Path(scratch)
    for release_ver in ("0.2.28", "0.2.28-dev." + commit[:7], "0.2.28-candidate." + commit):
        saved_version = version
        version = release_ver
        try:
            source = root / ("pub-" + release_ver)
            source.mkdir()
            _, amd_seal = fixture(source, "amd64")
            _, arm_seal = fixture(source, "arm64")
            target = root / ("out-" + release_ver)
            result = subprocess.run([
                sys.executable, str(script), "publish",
                "--source", str(source), "--out", str(target),
                "--commit", commit, "--tree", tree,
                "--version", release_ver, "--version-policy", "publish",
                "--run", "123", "--attempt", "1", "--web-sha", web,
            ], text=True, capture_output=True)
            assert result.returncode == 0, result.stderr
            meta = json.loads((target / "publish.json").read_text())
            assert meta["amd64Digest"] == amd_seal["digest"]
            assert meta["arm64Digest"] == arm_seal["digest"]
            top = json.loads((target / "index.json").read_text())
            assert len(top["manifests"]) == 1
            ref_desc = top["manifests"][0]
            assert ref_desc["digest"] == meta["indexDigest"]
            assert ref_desc["annotations"]["org.opencontainers.image.ref.name"] == "publish"
            index_blob = json.loads((target / "blobs/sha256" / ref_desc["digest"].split(":")[1]).read_text())
            assert index_blob["annotations"]["org.opencontainers.image.version"] == release_ver
            assert index_blob["annotations"]["org.opencontainers.image.revision"] == commit
            assert len(index_blob["manifests"]) == 4
            print("publish-" + release_ver, "passed")
        finally:
            version = saved_version
