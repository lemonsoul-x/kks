#!/usr/bin/env python3
"""Generate GitHub Release notes from CHANGELOG.md with commit-history fallback.

Priority:
1. Matching version section in CHANGELOG.md (compatible with Keep a Changelog & MyGo updater).
2. Automatic grouping of Git commits since the previous tag using Conventional Commits.
Always appends a concise installation guide and changelog link.
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys

CONVENTIONAL_RE = re.compile(
    r"^(?P<type>[a-zA-Z]+)(?:\((?P<scope>[^)]+)\))?(?P<breaking>!)?\s*[:：]\s*(?P<desc>.+)$"
)

GROUPS = [
    ("feat", "### ✨ 新特性 (Features)"),
    ("fix", "### 🐛 问题修复 (Bug Fixes)"),
    ("improve", "### ⚡ 性能与优化 (Improvements)"),
    ("other", "### 📦 工程与其它 (Chores & Others)"),
]

TYPE_TO_GROUP = {
    "feat": "feat",
    "feature": "feat",
    "fix": "fix",
    "bugfix": "fix",
    "perf": "improve",
    "refactor": "improve",
    "style": "improve",
}


def run_git(*args: str) -> str:
    res = subprocess.run(
        ["git", *args],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
        check=False,
    )
    if res.returncode != 0:
        return ""
    return res.stdout.strip()


def heading_version(token: str) -> str:
    if token.startswith("["):
        end = token.find("]")
        if end != -1:
            token = token[1:end]
    return token.lstrip("v")


def extract_changelog_section(path: str, version: str) -> str:
    if not path or not os.path.isfile(path):
        return ""
    with open(path, "r", encoding="utf-8") as f:
        text = f.read().replace("\r\n", "\n")

    target = version.lstrip("v")
    in_section = False
    lines: list[str] = []
    for line in text.split("\n"):
        if line.startswith("## "):
            if in_section:
                break
            rest = line[3:].strip()
            fields = rest.split()
            in_section = bool(fields) and heading_version(fields[0]) == target
            continue
        if in_section:
            lines.append(line)
    return "\n".join(lines).strip()


def resolve_ref(tag: str) -> str:
    if run_git("rev-parse", "--verify", f"refs/tags/{tag}"):
        return tag
    return "HEAD"


def find_previous_tag(ref: str, current_tag: str) -> str:
    # Prefer the closest reachable tag strictly before ref.
    candidate = run_git("describe", "--tags", "--abbrev=0", f"{ref}^")
    if candidate and candidate != current_tag:
        return candidate
    tags = [t for t in run_git("tag", "--sort=-v:refname").splitlines() if t and t != current_tag]
    return tags[0] if tags else ""


def format_commit(short_hash: str, subject: str, repo: str) -> tuple[str, str]:
    m = CONVENTIONAL_RE.match(subject.strip())
    if m:
        ctype = m.group("type").lower()
        scope = m.group("scope")
        breaking = bool(m.group("breaking"))
        desc = m.group("desc").strip()
        group = TYPE_TO_GROUP.get(ctype, "other")
        prefix = "⚠️ **Breaking**: " if breaking else ""
        if scope:
            text = f"{prefix}**{scope}**: {desc}"
        else:
            text = f"{prefix}{desc}"
    else:
        group = "other"
        text = subject.strip()

    if repo:
        ref = f"[`{short_hash}`](https://github.com/{repo}/commit/{short_hash})"
    else:
        ref = f"`{short_hash}`"
    return group, f"- {text} ({ref})"


def build_commit_notes(ref: str, prev_tag: str, repo: str) -> str:
    rev_range = f"{prev_tag}..{ref}" if prev_tag else ref
    raw = run_git("log", "--no-merges", "--format=%h%x1f%s", rev_range)
    if not raw:
        return "本次发布包含常规维护与构建更新。"

    buckets: dict[str, list[str]] = {key: [] for key, _ in GROUPS}
    for line in raw.splitlines():
        if "\x1f" not in line:
            continue
        short_hash, subject = line.split("\x1f", 1)
        group, item = format_commit(short_hash, subject, repo)
        buckets[group].append(item)

    sections: list[str] = []
    for key, title in GROUPS:
        if buckets[key]:
            sections.append(title + "\n\n" + "\n".join(buckets[key]))
    return "\n\n".join(sections)


def project_intro(tag: str) -> str:
    return "\n".join(
        [
            f"**KKS {tag}** —— 轻量、原生的跨平台 Kubernetes 桌面客户端。",
            "",
            "基于纯 Go（无 cgo）与 [MyGo](https://github.com/egoist/mygo) 构建，原生支持 macOS、Windows 与 Linux，提供多集群自动发现与切换、集群概览与告警聚合、资源拓扑地图、Pod 多容器日志 / YAML 在线编辑 / 内置原生终端、端口转发及全量 Kubernetes 资源浏览等一站式运维体验。",
        ]
    )


def install_guide(version: str) -> str:
    v = version.lstrip("v")
    return "\n".join(
        [
            "### 📥 安装包说明",
            "",
            "| 平台 | 架构 | 推荐安装包 |",
            "| --- | --- | --- |",
            f"| **macOS** | Apple Silicon (`arm64`) / Intel (`amd64`) | `kks-{v}-arm64.dmg` / `kks-{v}-amd64.dmg` |",
            f"| **Windows** | `amd64` / `arm64` | `kks-setup-{v}-amd64.exe` / `kks-setup-{v}-arm64.exe` |",
            f"| **Linux** | `amd64` / `arm64` | `.deb` / `.rpm` / `.tar.gz` |",
            "",
            "> macOS 安装包当前为 ad-hoc 签名，首次打开如遇系统拦截，可在终端运行：`xattr -dr com.apple.quarantine /Applications/kks.app`。",
            "> 所有产物校验和见附件 `SHA256SUMS.txt`。",
        ]
    )


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate GitHub Release notes")
    parser.add_argument("--tag", required=True, help="Release tag, e.g. v0.1.1")
    parser.add_argument("--repo", default="", help="GitHub repository owner/name")
    parser.add_argument("--changelog", default="CHANGELOG.md", help="Path to CHANGELOG.md")
    parser.add_argument(
        "--from-commits",
        action="store_true",
        help="Ignore CHANGELOG.md and generate directly from git commits",
    )
    args = parser.parse_args()

    version = args.tag.lstrip("v")
    ref = resolve_ref(args.tag)
    prev_tag = find_previous_tag(ref, args.tag)

    body = ""
    if not args.from_commits:
        body = extract_changelog_section(args.changelog, version)
    if not body:
        body = build_commit_notes(ref, prev_tag, args.repo)

    parts = [project_intro(args.tag), body, install_guide(version)]
    if args.repo:
        if prev_tag:
            parts.append(
                f"**Full Changelog**: https://github.com/{args.repo}/compare/{prev_tag}...{args.tag}"
            )
        else:
            parts.append(f"**Commits**: https://github.com/{args.repo}/commits/{args.tag}")

    sys.stdout.write("\n\n---\n\n".join(parts) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
