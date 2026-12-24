"""Check local Markdown file links and the project task index."""

import re
import subprocess
from pathlib import Path
from urllib.parse import unquote, urlsplit


def links(text):
    fence = None
    for number, line in enumerate(text.splitlines(), 1):
        marker = line.lstrip()[:3]
        if marker in ("```", "~~~"):
            if fence is None:
                fence = marker
            elif marker == fence:
                fence = None
            continue
        if fence:
            continue
        line = re.sub(r"`[^`]*`", "", line)
        for match in re.finditer(r"\]\((<[^>]+>|[^\s)]+)(?:\s+[^)]*)?\)", line):
            url = urlsplit(match[1].strip("<>"))
            if url.path and not url.scheme and not url.netloc:
                yield number, unquote(url.path)


def check(root, files):
    tasks = root / "tasks"
    index = tasks / "README.md"
    rows = re.findall(
        r"^\|\s*(\d+)\s*\|\s*\[[^\]]+\]\(([^)]+)\)",
        index.read_text(encoding="utf-8"), re.MULTILINE,
    )
    listed = {}
    for task_id, name in rows:
        if task_id in listed:
            yield f"tasks/README.md: duplicate ID {task_id}"
        listed[task_id] = name

    for file in files:
        relative = file.relative_to(root)
        text = file.read_text(encoding="utf-8")
        for line, path in links(text):
            target = (root / path.lstrip("/") if path.startswith("/") else file.parent / path)
            if not target.resolve().is_relative_to(root) or not target.exists():
                yield f"{relative}:{line}: missing local target {path}"

        if file.parent != tasks or file.name in {"README.md", "_template.md"}:
            continue
        task_id = file.name.split("-", 1)[0]
        if not re.fullmatch(r"\d{2,}-[\w-]+\.md", file.name) or f"- ID: {task_id}" not in text.splitlines():
            yield f"{relative}: invalid filename or task ID"
        if listed.get(task_id) != file.name:
            yield f"{relative}: missing or mismatched task index entry"
        else:
            del listed[task_id]

    for task_id, name in listed.items():
        yield f"tasks/README.md: unmatched entry {task_id} ({name})"


if __name__ == "__main__":
    root = Path(__file__).resolve().parents[2]
    paths = subprocess.check_output(
        ["git", "ls-files", "-z", "--", "*.md"], cwd=root
    ).decode("utf-8").split("\0")
    files = [root / path for path in paths if path]
    errors = list(check(root, files))
    if errors:
        raise SystemExit("\n".join(errors))
    print(f"Checked {len(files)} Markdown files and the task index.")
