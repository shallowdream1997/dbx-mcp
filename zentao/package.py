#!/usr/bin/env python3
"""Build the ZenTao DBX package with the official dbx-plugin CLI."""
from __future__ import annotations
import os
import pathlib
import subprocess

ROOT = pathlib.Path(__file__).resolve().parent
TARGET = os.environ.get("DBX_PLUGIN_TARGET", "darwin-arm64")
OUT = ROOT / "dist"
OUT.mkdir(exist_ok=True)
subprocess.run([
    "dbx-plugin", "package", str(ROOT),
    "--target", TARGET,
    "--output-dir", str(OUT),
], check=True)
