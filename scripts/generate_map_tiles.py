#!/usr/bin/env python3
"""Offline tile pyramid generator for ProjectTau /wrapped station maps.

Renders TauCetiStation/TauCetiClassic .dmm maps with SpacemanDMM dmm-tools and
slices them into immutable WebP tile pyramids under data/map_tiles/.

- Box Station: yearly revisions (2022..2026), deduplicated by raw PNG SHA-256.
- Gamma, Falcon, Prometheus: single revision from current master HEAD.
"""

from __future__ import annotations

import argparse
import base64
import collections
import datetime
import hashlib
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path
from typing import Dict, List, Optional, Tuple

from PIL import Image

DMM_TOOLS_VERSION = "suite-1.12"
DMM_TOOLS_BASE_URL = (
    f"https://github.com/SpaceManiac/SpacemanDMM/releases/download/"
    f"{DMM_TOOLS_VERSION}"
)
TCC_REPO_URL = "https://github.com/TauCetiStation/TauCetiClassic.git"

TILE_SIZE = 256
MAP_TILES = 255
VIRTUAL_TILES = 256
RAW_SIDE = MAP_TILES * 32  # 8160
PADDED_SIDE = VIRTUAL_TILES * 32  # 8192
MAX_ZOOM = 3
ALL_MAPS = ("box", "gamma", "falcon", "prometheus")

SINGLE_MAPS = {
    "gamma": ("maps/gamma/gamma.dmm", "gamma-1.png"),
    "falcon": ("maps/falcon/falcon.dmm", "falcon-1.png"),
    "prometheus": ("maps/prometheus/prometheus.dmm", "prometheus-1.png"),
}


def default_box_years() -> List[int]:
    end_year = max(2026, datetime.date.today().year)
    return list(range(2022, end_year + 1))


def dmm_tools_binary_name() -> str:
    return "dmm-tools.exe" if os.name == "nt" else "dmm-tools"


def git_longpaths_args() -> List[str]:
    return ["-c", "core.longpaths=true"] if os.name == "nt" else []


def log(msg: str) -> None:
    print(f"[mapgen] {msg}", flush=True)


def run(cmd: List[str], cwd: Optional[Path] = None, check: bool = True) -> subprocess.CompletedProcess:
    log(f"$ {' '.join(cmd)}")
    return subprocess.run(cmd, cwd=str(cwd) if cwd else None, check=check)


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def ensure_dmm_tools(work_dir: Path, explicit_path: Optional[Path] = None) -> Path:
    env_override = os.environ.get("DMM_TOOLS_PATH", "").strip()
    if explicit_path is not None:
        candidate = explicit_path
    elif env_override:
        candidate = Path(env_override)
    else:
        candidate = None

    if candidate is not None:
        if not candidate.exists():
            raise RuntimeError(f"Configured dmm-tools binary not found: {candidate}")
        return candidate

    bin_name = dmm_tools_binary_name()
    dmm_path = work_dir / bin_name
    if not dmm_path.exists():
        url = f"{DMM_TOOLS_BASE_URL}/{bin_name}"
        log(f"Downloading dmm-tools ({DMM_TOOLS_VERSION}) from {url} -> {dmm_path}")
        tmp = dmm_path.with_name(bin_name + ".part")
        urllib.request.urlretrieve(url, tmp)
        if os.name != "nt":
            os.chmod(tmp, 0o755)
        tmp.replace(dmm_path)
    elif os.name != "nt":
        mode = dmm_path.stat().st_mode
        if not (mode & stat.S_IXUSR):
            os.chmod(dmm_path, 0o755)
    return dmm_path


def ensure_repo(work_dir: Path, skip_fetch: bool = False) -> Path:
    repo = work_dir / "TauCetiClassic"
    if not (repo / ".git").exists():
        log(f"Cloning {TCC_REPO_URL} -> {repo}")
        run(
            ["git", "clone"]
            + git_longpaths_args()
            + ["--no-tags", "--single-branch", "--branch", "master", TCC_REPO_URL, str(repo)]
        )
    elif not skip_fetch:
        run(["git", "fetch", "--no-tags", "origin", "master"], cwd=repo)
    return repo


def checkout_commit(repo: Path, ref: str) -> Tuple[str, str]:
    run(["git"] + git_longpaths_args() + ["checkout", "--force", ref], cwd=repo)
    run(["git", "clean", "-fd"], cwd=repo)
    out = subprocess.check_output(
        ["git", "show", "-s", "--format=%H|%cs", "HEAD"], cwd=str(repo), text=True
    ).strip()
    sha, date_str = out.split("|", 1)
    return sha, date_str


def resolve_head_commit(repo: Path) -> Tuple[str, str]:
    out = subprocess.check_output(
        ["git", "log", "-1", "--format=%H|%cs", "origin/master"],
        cwd=str(repo),
        text=True,
    ).strip()
    if not out or "|" not in out:
        raise RuntimeError("Could not resolve origin/master HEAD commit")
    sha, date_str = out.split("|", 1)
    return sha, date_str


def resolve_box_year_commit(repo: Path, year: int, head_year: int) -> Tuple[str, str]:
    if year >= head_year:
        return resolve_head_commit(repo)
    out = subprocess.check_output(
        [
            "git",
            "log",
            "-1",
            f"--before={year}-12-31T23:59:59Z",
            "--format=%H|%cs",
            "origin/master",
            "--",
            "maps/boxstation/boxstation.dmm",
        ],
        cwd=str(repo),
        text=True,
    ).strip()
    if not out or "|" not in out:
        raise RuntimeError(f"Could not resolve boxstation.dmm commit for year {year}")
    sha, date_str = out.split("|", 1)
    return sha, date_str


def render_maps(
    dmm_tools: Path,
    repo: Path,
    out_dir: Path,
    dmm_rel_paths: List[str],
    jobs: int = 0,
    disable_passes: Optional[str] = None,
) -> None:
    if out_dir.exists():
        shutil.rmtree(out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)
    cmd = [
        str(dmm_tools),
        "-e",
        "taucetistation.dme",
        "--jobs",
        str(jobs),
        "minimap",
        "-o",
        str(out_dir),
    ]
    if disable_passes:
        cmd.extend(["--disable", disable_passes])
    cmd.extend(dmm_rel_paths)
    t0 = time.time()
    proc = subprocess.run(cmd, cwd=str(repo), capture_output=True, text=True)
    elapsed = time.time() - t0
    if proc.stdout:
        for line in proc.stdout.strip().splitlines()[-10:]:
            log(f"  [dmm-out] {line}")
    if proc.returncode != 0:
        if proc.stderr:
            for line in proc.stderr.strip().splitlines()[-40:]:
                log(f"  [dmm-err] {line}")
        raise RuntimeError(f"dmm-tools failed (rc={proc.returncode}) after {elapsed:.1f}s")
    if proc.stderr:
        errs = proc.stderr.strip().splitlines()
        log(f"  [dmm-stderr] {len(errs)} lines (last: {errs[-1] if errs else ''})")
    log(f"  rendered {len(dmm_rel_paths)} map(s) in {elapsed:.1f}s")


def compute_crop_bounds(overview: Image.Image) -> Dict[str, int]:
    """Compute padded square crop {x, y, size} in 0..1024 virtual units from main RGBA hull."""
    alpha = overview.getchannel("A")
    pix = alpha.load()
    grid = [0] * (256 * 256)
    for ty in range(255):
        py0 = ty * 4
        for tx in range(255):
            px0 = tx * 4
            cnt = 0
            for dy in range(4):
                for dx in range(4):
                    if pix[px0 + dx, py0 + dy] > 20:
                        cnt += 1
            if cnt >= 6:
                grid[ty * 256 + tx] = 1

    visited = bytearray(256 * 256)
    best: List[Tuple[int, int]] = []
    for ty in range(255):
        for tx in range(255):
            idx = ty * 256 + tx
            if not grid[idx] or visited[idx]:
                continue
            visited[idx] = 1
            q = collections.deque([(tx, ty)])
            comp = [(tx, ty)]
            while q:
                cx, cy = q.popleft()
                for nx, ny in ((cx - 1, cy), (cx + 1, cy), (cx, cy - 1), (cx, cy + 1)):
                    if 0 <= nx < 255 and 0 <= ny < 255:
                        nidx = ny * 256 + nx
                        if grid[nidx] and not visited[nidx]:
                            visited[nidx] = 1
                            q.append((nx, ny))
                            comp.append((nx, ny))
            if len(comp) > len(best):
                best = comp

    if not best:
        return {"x": 0, "y": 0, "size": 1024}

    min_tx = min(p[0] for p in best)
    max_tx = max(p[0] for p in best)
    min_ty = min(p[1] for p in best)
    max_ty = max(p[1] for p in best)

    pad = 20
    x0 = max(0, min_tx * 4 - pad)
    y0 = max(0, min_ty * 4 - pad)
    x1 = min(1024, (max_tx + 1) * 4 + pad)
    y1 = min(1024, (max_ty + 1) * 4 + pad)

    size = max(x1 - x0, y1 - y0, 128)
    size = min(1024, size)
    cx = (x0 + x1) / 2.0
    cy = (y0 + y1) / 2.0
    cx_min = max(0, min(1024 - size, int(round(cx - size / 2.0))))
    cy_min = max(0, min(1024 - size, int(round(cy - size / 2.0))))
    return {"x": cx_min, "y": cy_min, "size": int(size)}


def slice_pyramid(
    raw_png: Path,
    dest_rev_dir: Path,
    label: str,
    commit: str,
    date_str: str,
    z3_quality: Optional[int],
) -> Dict:
    log(f"Slicing {raw_png.name} -> {dest_rev_dir} (z3={'lossless' if z3_quality is None else f'q{z3_quality}'})")
    with Image.open(raw_png) as src:
        rgba = src.convert("RGBA")
        w, h = rgba.size
        alpha_ext = rgba.getchannel("A").getextrema()
        log(f"  source size: {w}x{h}, alpha extrema: {alpha_ext}")
        if w != RAW_SIDE or h != RAW_SIDE:
            raise RuntimeError(f"Unexpected dimensions for {raw_png}: {w}x{h} (expected {RAW_SIDE}x{RAW_SIDE})")

        canvas = Image.new("RGBA", (PADDED_SIDE, PADDED_SIDE), (0, 0, 0, 0))
        canvas.paste(rgba, (0, 0))

    if dest_rev_dir.exists():
        shutil.rmtree(dest_rev_dir)
    dest_rev_dir.mkdir(parents=True, exist_ok=True)

    # Exact 2x step downscaling: z=3 (8192) -> z=2 (4096) -> z=1 (2048) -> overview (1024)
    levels: Dict[int, Image.Image] = {3: canvas}
    levels[2] = levels[3].resize((4096, 4096), Image.Resampling.LANCZOS)
    levels[1] = levels[2].resize((2048, 2048), Image.Resampling.LANCZOS)
    overview = levels[1].resize((1024, 1024), Image.Resampling.LANCZOS)

    overview_path = dest_rev_dir / "overview.webp"
    overview.save(overview_path, "WEBP", quality=88, method=6)
    crop = compute_crop_bounds(overview)

    present: Dict[str, str] = {}
    total_bytes = overview_path.stat().st_size
    total_tiles = 0

    for z in (1, 2, 3):
        lvl_img = levels[z]
        grid = 1 << (z + 2)  # 8, 16, 32
        z_dir = dest_rev_dir / str(z)
        z_dir.mkdir(parents=True, exist_ok=True)
        bits = bytearray((grid * grid + 7) >> 3)
        z_tiles = 0
        z_bytes = 0

        for ty in range(grid):
            py = ty * TILE_SIZE
            for tx in range(grid):
                px = tx * TILE_SIZE
                tile = lvl_img.crop((px, py, px + TILE_SIZE, py + TILE_SIZE))
                if tile.getchannel("A").getextrema()[1] <= 8:
                    continue
                out_tile = z_dir / f"{tx}_{ty}.webp"
                if z == 3:
                    if z3_quality is None:
                        tile.save(out_tile, "WEBP", lossless=True, method=4)
                    else:
                        tile.save(out_tile, "WEBP", quality=z3_quality, method=5)
                else:
                    tile.save(out_tile, "WEBP", quality=90, method=5)
                idx = ty * grid + tx
                bits[idx >> 3] |= 1 << (idx & 7)
                z_tiles += 1
                z_bytes += out_tile.stat().st_size

        present[str(z)] = base64.b64encode(bytes(bits)).decode("ascii")
        total_tiles += z_tiles
        total_bytes += z_bytes
        log(f"  z={z}: {z_tiles}/{grid * grid} tiles, {z_bytes / (1024 * 1024):.2f} MB")

    log(f"  total: {total_tiles} tiles + overview ({overview_path.stat().st_size / 1024:.0f} KB), {total_bytes / (1024 * 1024):.2f} MB, crop={crop}")
    return {
        "label": label,
        "commit": commit[:10],
        "date": date_str,
        "max_zoom": MAX_ZOOM,
        "format": "webp",
        "overview": "overview.webp",
        "crop": crop,
        "present": present,
    }


def dir_size_bytes(path: Path) -> int:
    total = 0
    for root, _, files in os.walk(path):
        for fn in files:
            total += os.path.getsize(os.path.join(root, fn))
    return total


def is_manifest_ready(out_dir: Path, requested_maps: List[str], years: List[int]) -> bool:
    manifest_path = out_dir / "manifest.json"
    if not manifest_path.is_file():
        return False
    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except Exception:
        return False
    if not isinstance(manifest, dict) or manifest.get("version") != 1:
        return False
    maps_obj = manifest.get("maps")
    if not isinstance(maps_obj, dict):
        return False

    def overview_exists(map_key: str, revs: Dict, rev_id: object) -> bool:
        if not isinstance(rev_id, str) or not rev_id:
            return False
        rev = revs.get(rev_id)
        if not isinstance(rev, dict):
            return False
        overview_name = rev.get("overview") or "overview.webp"
        return (out_dir / map_key / rev_id / overview_name).is_file()

    for mk in requested_maps:
        entry = maps_obj.get(mk)
        if not isinstance(entry, dict):
            return False
        revs = entry.get("revisions")
        if not isinstance(revs, dict) or not revs:
            return False
        if not overview_exists(mk, revs, entry.get("default")):
            return False
        if mk == "box":
            years_map = entry.get("years")
            if not isinstance(years_map, dict):
                return False
            for yr in years:
                if not overview_exists(mk, revs, years_map.get(str(yr))):
                    return False
    return True


def main() -> int:
    if os.name != "nt":
        os.umask(0o022)

    parser = argparse.ArgumentParser(description="Generate WebP map tile pyramids for ProjectTau.")
    parser.add_argument(
        "--work-dir",
        type=Path,
        default=Path(tempfile.gettempdir()) / "projecttau_mapgen",
        help="Temporary directory outside the repo for dmm-tools and TauCetiClassic.",
    )
    parser.add_argument(
        "--out-dir",
        type=Path,
        default=Path(__file__).resolve().parent.parent / "data" / "map_tiles",
        help="Output directory for generated map tiles and manifest.json.",
    )
    parser.add_argument(
        "--dmm-tools",
        type=Path,
        default=None,
        help="Explicit path to a preinstalled dmm-tools binary (or set DMM_TOOLS_PATH).",
    )
    parser.add_argument(
        "--jobs",
        type=int,
        default=0,
        help="Thread count passed to dmm-tools --jobs (0 = auto, 1 = gentle single-threaded).",
    )
    parser.add_argument(
        "--maps",
        nargs="+",
        default=list(ALL_MAPS),
        help="Subset of maps to generate (default: box gamma falcon prometheus).",
    )
    parser.add_argument("--skip-fetch", action="store_true", help="Do not git fetch origin/master.")
    parser.add_argument("--reuse-raw", action="store_true", help="Reuse already rendered raw PNGs in <work-dir>/raw.")
    parser.add_argument("--z3-quality", type=int, default=None, help="Use lossy WebP quality for z=3 instead of lossless.")
    parser.add_argument("--years", nargs="*", type=int, default=default_box_years(), help="Box Station years to generate.")
    parser.add_argument("--skip-if-ready", action="store_true", help="Exit 0 immediately if manifest.json already covers requested maps/years.")
    parser.add_argument("--force", action="store_true", help="Force regeneration even if --skip-if-ready is set.")
    parser.add_argument("--cleanup-work-dir", action="store_true", help="Remove --work-dir after completion (or failure) to reclaim disk space.")
    args = parser.parse_args()

    requested_maps: List[str] = []
    for m in args.maps:
        mk = m.strip().lower()
        if mk not in ALL_MAPS:
            parser.error(f"Unknown map key {m!r}; expected one of {', '.join(ALL_MAPS)}")
        if mk not in requested_maps:
            requested_maps.append(mk)

    years = sorted(set(args.years))
    want_box = "box" in requested_maps
    single_targets = [mk for mk in ("gamma", "falcon", "prometheus") if mk in requested_maps]
    if want_box and not years:
        parser.error("--years must contain at least one year when 'box' is selected")

    work_dir: Path = args.work_dir.resolve()
    out_dir: Path = args.out_dir.resolve()

    if args.skip_if_ready and not args.force and is_manifest_ready(out_dir, requested_maps, years):
        log(f"Manifest already up to date ({out_dir / 'manifest.json'}), skipping generation.")
        return 0

    raw_root = work_dir / "raw"
    work_dir.mkdir(parents=True, exist_ok=True)
    raw_root.mkdir(parents=True, exist_ok=True)
    out_dir.mkdir(parents=True, exist_ok=True)

    try:
        dmm_tools = ensure_dmm_tools(work_dir, explicit_path=args.dmm_tools)
        repo = ensure_repo(work_dir, skip_fetch=args.skip_fetch)

        # 1. Resolve commits
        head_sha, head_date = resolve_head_commit(repo)
        head_year = max(2026, datetime.date.today().year)
        log(f"master HEAD: {head_sha[:10]} ({head_date})")

        box_targets: List[Tuple[int, str, str]] = []
        if want_box:
            for yr in years:
                sha, d_str = resolve_box_year_commit(repo, yr, head_year)
                box_targets.append((yr, sha, d_str))
                log(f"box {yr}: {sha[:10]} ({d_str})")

        # 2. Render current master HEAD (selected current maps in one dmm-tools invocation)
        current_raw_dir = raw_root / f"head_{head_sha[:8]}"
        head_dmm_paths: List[str] = []
        expected_head_pngs: Dict[str, Path] = {}
        if want_box and any(sha == head_sha for _, sha, _ in box_targets):
            head_dmm_paths.append("maps/boxstation/boxstation.dmm")
            expected_head_pngs["box"] = current_raw_dir / "boxstation-1.png"
        for mk in single_targets:
            dmm_rel, png_name = SINGLE_MAPS[mk]
            head_dmm_paths.append(dmm_rel)
            expected_head_pngs[mk] = current_raw_dir / png_name

        if head_dmm_paths:
            if args.reuse_raw and all(p.exists() for p in expected_head_pngs.values()):
                log(f"Reusing cached HEAD renders in {current_raw_dir}")
            else:
                checkout_commit(repo, head_sha)
                render_maps(dmm_tools, repo, current_raw_dir, head_dmm_paths, jobs=args.jobs)
                for mk, p in expected_head_pngs.items():
                    if not p.exists():
                        raise RuntimeError(f"Expected rendered PNG missing for {mk}: {p}")

        # 3. Render historical Box Station commits
        box_raw_by_year: Dict[int, Path] = {}
        for yr, sha, d_str in box_targets:
            if sha == head_sha:
                box_raw_by_year[yr] = expected_head_pngs["box"]
                continue
            yr_raw_dir = raw_root / f"box_{yr}_{sha[:8]}"
            png_path = yr_raw_dir / "boxstation-1.png"
            if args.reuse_raw and png_path.exists():
                log(f"Reusing cached Box {yr} render: {png_path}")
            else:
                checkout_commit(repo, sha)
                render_maps(dmm_tools, repo, yr_raw_dir, ["maps/boxstation/boxstation.dmm"], jobs=args.jobs)
                if not png_path.exists():
                    raise RuntimeError(f"Expected rendered PNG missing for box {yr}: {png_path}")
            box_raw_by_year[yr] = png_path

        # Leave repo on master HEAD cleanly if we switched away
        if not args.cleanup_work_dir:
            try:
                checkout_commit(repo, head_sha)
            except Exception as exc:
                log(f"Warning: could not restore HEAD: {exc}")

        # 4. Slice into WebP pyramids with deduplication for Box Station
        manifest_maps: Dict[str, Dict] = {}

        if want_box:
            box_years_map: Dict[str, str] = {}
            box_revs: Dict[str, Dict] = {}
            box_sha_to_rev: Dict[str, str] = {}
            for yr, sha, d_str in box_targets:
                raw_png = box_raw_by_year[yr]
                digest = sha256_file(raw_png)
                if digest in box_sha_to_rev:
                    rev_id = box_sha_to_rev[digest]
                    log(f"Box {yr} identical to revision {rev_id} (deduplicated)")
                    box_years_map[str(yr)] = rev_id
                    continue
                rev_id = f"{yr}-{sha[:8]}"
                meta = slice_pyramid(
                    raw_png,
                    out_dir / "box" / rev_id,
                    label=str(yr),
                    commit=sha,
                    date_str=d_str,
                    z3_quality=args.z3_quality,
                )
                box_revs[rev_id] = meta
                box_years_map[str(yr)] = rev_id
                box_sha_to_rev[digest] = rev_id

            latest_yr = str(max(yr for yr, _, _ in box_targets))
            manifest_maps["box"] = {
                "default": box_years_map[latest_yr],
                "years": box_years_map,
                "revisions": box_revs,
            }

        for mk in single_targets:
            rev_id = f"current-{head_sha[:8]}"
            meta = slice_pyramid(
                expected_head_pngs[mk],
                out_dir / mk / rev_id,
                label=head_date,
                commit=head_sha,
                date_str=head_date,
                z3_quality=args.z3_quality,
            )
            manifest_maps[mk] = {
                "default": rev_id,
                "years": {},
                "revisions": {rev_id: meta},
            }

        manifest = {
            "version": 1,
            "tile_size": TILE_SIZE,
            "map_tiles": MAP_TILES,
            "virtual_tiles": VIRTUAL_TILES,
            "maps": manifest_maps,
        }
        manifest_tmp = out_dir / "manifest.json.tmp"
        manifest_tmp.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        manifest_tmp.replace(out_dir / "manifest.json")

        total_mb = dir_size_bytes(out_dir) / (1024 * 1024)
        log(f"Done! Output directory: {out_dir} ({total_mb:.2f} MB total)")
        return 0
    finally:
        if args.cleanup_work_dir and work_dir.exists():
            log(f"Cleaning up temporary work directory: {work_dir}")
            shutil.rmtree(work_dir, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
