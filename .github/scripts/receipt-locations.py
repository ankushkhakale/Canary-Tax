"""Link reported labels to matching added lines in the candidate diff."""

import html
import os
import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import quote


def changed_lines(base, head):
    revisions = ["--no-ext-diff", "--no-textconv", "--no-renames", base, head]
    files = subprocess.check_output(
        ["git", "diff", "--name-only", "-z", *revisions, "--"]
    ).split(b"\0")
    for raw_path in filter(None, files):
        path = os.fsdecode(raw_path)
        diff = subprocess.check_output(
            ["git", "--literal-pathspecs", "diff", "--unified=0", "--no-color",
             *revisions, "--", path],
            text=True, errors="replace",
        )
        line_number = None
        for line in diff.splitlines():
            hunk = re.match(r"^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@", line)
            if hunk:
                line_number = int(hunk[1])
            elif line_number is not None and line.startswith(("+", " ")):
                if line.startswith("+"):
                    yield path, line_number, line[1:]
                line_number += 1


def append_locations(receipt_path, base, head):
    receipt = receipt_path.read_text(encoding="utf-8")
    labels = list(dict.fromkeys(re.findall(r"^- `([^`\n]+)`: \d+ ->", receipt, re.M)))
    if not labels:
        return

    lines = list(changed_lines(base, head))
    repo_url = f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}"
    locations = ["", "#### Candidate diff locations", ""]
    for label in labels:
        token = re.compile(rf"(?<![\w:]){re.escape(label)}(?![\w:])")
        matches = [(path, line) for path, line, text in lines if token.search(text)]
        if not matches:
            locations.append(f"- `{label}` has no matching added line in the diff.")
            continue
        for path, line in matches[:5]:
            url = f"{repo_url}/blob/{head}/{quote(path)}#L{line}"
            location = html.escape(path).replace("[", "&#91;").replace("]", "&#93;")
            locations.append(f"- `{label}` appears at [{location}:{line}]({url}).")
        if len(matches) > 5:
            locations.append(f"- `{label}` has {len(matches) - 5} more matching lines.")

    receipt_path.write_text(receipt.rstrip() + "\n" + "\n".join(locations) + "\n", encoding="utf-8")


if __name__ == "__main__":
    append_locations(Path(sys.argv[1]), sys.argv[2], sys.argv[3])
