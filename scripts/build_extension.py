"""Builds the Chrome Web Store zip of the extension: its files as they are, the manifest
without `key` (the store gives the extension its own id).
Usage: python -I scripts/build_extension.py [out dir]"""
import json, pathlib, sys, zipfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
EXT = ROOT / "extension"
out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ROOT / "dist")
manifest = json.loads((EXT / "manifest.json").read_text())
version = manifest["version"]
manifest.pop("key", None)
out.mkdir(parents=True, exist_ok=True)
zip_path = out / f"redpencil-extension-{version}.zip"
with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as z:
    z.writestr("manifest.json", json.dumps(manifest, indent=2, ensure_ascii=False))
    for f in sorted(EXT.rglob("*")):
        rel = f.relative_to(EXT)
        if f.is_dir() or rel.name == "manifest.json" or any(p.startswith(".") for p in rel.parts) or f.suffix == ".svg":
            continue
        z.writestr(rel.as_posix(), f.read_bytes())
print(zip_path)
